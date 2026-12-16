use super::*;
use bitwarden_core::client::{
    login_method::UserLoginMethod,
    persisted_state::{AUTHENTICATION_TOKENS, AuthenticationTokens, USER_LOGIN_METHOD},
};
use bitwarden_state::{registry::StateRegistry, settings::Setting};

pub(super) struct State {
    tokens: Setting<AuthenticationTokens>,
    method: Setting<UserLoginMethod>,
    endpoints: Endpoints,
    client_id: String,
}

impl State {
    pub(super) fn new(
        registry: &StateRegistry,
        endpoints: Endpoints,
        client_id: &str,
    ) -> Result<Self> {
        Ok(Self {
            tokens: registry.setting(AUTHENTICATION_TOKENS)?,
            method: registry.setting(USER_LOGIN_METHOD)?,
            endpoints,
            client_id: client_id.into(),
        })
    }
}

#[derive(serde::Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
struct Snapshot {
    endpoints: Endpoints,
    email: String,
    client_id: String,
    tokens: AuthenticationTokens,
    kdf: bitwarden_crypto::Kdf,
    user_id: UserId,
    user_key: String,
    private_key: EncString,
}

impl Drop for Snapshot {
    fn drop(&mut self) {
        self.tokens.access_token.zeroize();
        self.tokens.refresh_token.zeroize();
        self.user_key.zeroize();
    }
}

impl Snapshot {
    fn validate(&self) -> Result<()> {
        let jwt: JwtToken = self.tokens.access_token.parse()?;
        anyhow::ensure!(
            jwt.sub.parse::<UserId>()? == self.user_id
                && !self.email.trim().is_empty()
                && matches!(self.client_id.as_str(), "web" | "cli")
                && self.endpoints.ca_cert_pem.is_empty()
                && self
                    .tokens
                    .refresh_token
                    .as_ref()
                    .is_some_and(|t| !t.is_empty())
                && self.tokens.expires_on >= 0
        );
        for url in [
            &self.endpoints.vault_url,
            &self.endpoints.api_url,
            &self.endpoints.identity_url,
        ] {
            let url = reqwest::Url::parse(url)?;
            anyhow::ensure!(
                matches!(url.scheme(), "http" | "https")
                    && url.has_host()
                    && url.username().is_empty()
                    && url.password().is_none()
                    && url.query().is_none()
                    && url.fragment().is_none()
            );
        }
        Ok(())
    }
}

pub fn save(session: &Session) -> Result<Vec<u8>> {
    session.runtime.block_on(async {
        let client = &session.client;
        // Password login initializes the keystore without persisting the wrapped private key.
        let profile = client
            .internal
            .get_api_configurations()
            .api_client
            .accounts_api()
            .get_profile()
            .await
            .context("request account profile")?;
        let snapshot = Snapshot {
            endpoints: session.portable.endpoints.clone(),
            email: session.source.email.clone(),
            client_id: session.portable.client_id.clone(),
            tokens: session
                .portable
                .tokens
                .get()
                .await?
                .context("missing login tokens")?,
            kdf: client.internal.get_kdf().await?,
            user_id: UserId::new(profile.id.context("missing profile ID")?),
            user_key: client.crypto().get_user_encryption_key().await?.to_string(),
            private_key: profile
                .private_key
                .context("missing encrypted private key")?
                .parse()?,
        };
        snapshot
            .validate()
            .map_err(|_| anyhow!("server did not provide a reusable session"))?;
        Ok(serde_json::to_vec(&snapshot)?)
    })
}

pub fn restore(bytes: &[u8]) -> Result<Box<Session>> {
    let snapshot: Snapshot = serde_json::from_slice(bytes)?;
    snapshot.validate()?;
    let (session, _) = build_session(
        &snapshot.endpoints,
        snapshot.email.clone(),
        &snapshot.client_id,
    )?;
    session.runtime.block_on(async {
        session
            .client
            .crypto()
            .initialize_user_crypto(InitUserCryptoRequest {
                user_id: Some(snapshot.user_id),
                email: snapshot.email.clone(),
                kdf_params: snapshot.kdf.clone(),
                account_cryptographic_state: WrappedAccountCryptographicState::V1 {
                    private_key: snapshot.private_key.clone(),
                },
                method: InitUserCryptoMethod::DecryptedKey {
                    decrypted_user_key: snapshot.user_key.clone(),
                },
                upgrade_token: None,
            })
            .await?;
        // initialize_user_crypto leaves client_id empty. Renewal needs the original grant's client.
        session
            .portable
            .method
            .update(UserLoginMethod::Username {
                email: snapshot.email.clone(),
                kdf: snapshot.kdf.clone(),
                client_id: snapshot.client_id.clone(),
            })
            .await?;
        session
            .portable
            .tokens
            .update(snapshot.tokens.clone())
            .await?;
        Ok::<_, anyhow::Error>(())
    })?;
    Ok(Box::new(session))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn refuses_incomplete_state_before_connecting() {
        for input in [b"null".as_slice(), b"{}", br#"{"tokens":{}}"#, b"invalid"] {
            assert!(restore(input).is_err());
        }
    }
}
