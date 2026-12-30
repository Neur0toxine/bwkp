package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/Neur0toxine/bwkp/pkg/bwapi"
)

func Login(ctx context.Context, client bwapi.Client, request bwapi.LoginRequest, totp TOTPProvider, device DeviceVerificationProvider) (data []byte, err error) {
	defer clear(request.MasterPassword)
	session, err := loginSession(ctx, client, request, totp, device)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, session.Close()) }()
	saver, ok := session.(bwapi.SessionSaver)
	if !ok {
		return nil, errors.New("client does not support saving sessions")
	}
	return saver.Save(ctx)
}

func loginSession(ctx context.Context, client bwapi.Client, request bwapi.LoginRequest, totp TOTPProvider, deviceVerification DeviceVerificationProvider) (bwapi.Session, error) {
	if request.SessionData != nil {
		defer clear(request.SessionData)
		restorer, ok := client.(bwapi.SessionRestorer)
		if !ok {
			return nil, errors.New("client does not support session restoration")
		}
		return restorer.Restore(ctx, request.SessionData)
	}
	for {
		session, err := client.Login(ctx, request)
		if err == nil {
			return session, nil
		}
		if challenge, ok := errors.AsType[*bwapi.TwoFactorRequiredError](err); ok && request.TOTP == "" {
			if totp == nil {
				return nil, challenge
			}
			code, promptErr := totp(ctx)
			if promptErr != nil {
				return nil, fmt.Errorf("read TOTP: %w", promptErr)
			}
			request.TOTP = code
			continue
		}
		if challenge, ok := errors.AsType[*bwapi.DeviceVerificationRequiredError](err); ok && request.DeviceVerificationCode == "" {
			if deviceVerification == nil {
				return nil, challenge
			}
			code, promptErr := deviceVerification(ctx, challenge.Message)
			if promptErr != nil {
				return nil, fmt.Errorf("read device verification code: %w", promptErr)
			}
			request.DeviceVerificationCode = code
			continue
		}
		return nil, fmt.Errorf("log in: %w", err)
	}
}
