# syntax=docker/dockerfile:1.7
FROM docker.io/library/rust:1.93.1-trixie AS build
ARG GO_VERSION=1.26.5
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_DATE=unknown
RUN apt-get update \
    && apt-get install --yes --no-install-recommends \
       binutils ca-certificates cmake curl file g++ gcc git libc6-dev make pkg-config python3 \
    && rm -rf /var/lib/apt/lists/* \
    && curl --fail --silent --show-error --location "https://go.dev/dl/go${GO_VERSION}.linux-$(dpkg --print-architecture | sed 's/amd64/amd64/;s/arm64/arm64/').tar.gz" -o /tmp/go.tar.gz \
    && tar -C /usr/local -xzf /tmp/go.tar.gz \
    && rm /tmp/go.tar.gz
ENV PATH=/usr/local/go/bin:$PATH
WORKDIR /src
COPY . .
RUN ./build/install-upx.sh /usr/local/bin \
    && VERSION="$VERSION" COMMIT="$COMMIT" BUILD_DATE="$BUILD_DATE" go tool mage build

FROM scratch AS artifact
COPY --from=build /src/dist/bwkp /bwkp

FROM docker.io/library/alpine:latest AS cron
LABEL org.opencontainers.image.source="https://github.com/Neur0toxine/bwkp"
SHELL ["/bin/ash", "-eo", "pipefail", "-c"]
RUN apk add --no-cache ca-certificates tzdata \
    && command -v flock \
    && case "$(apk --print-arch)" in \
         x86_64) arch=amd64; sha=e618162b8c48b42027460defcfebf68349011c99c65e263a9965623a035be48f ;; \
         aarch64) arch=arm64; sha=24b5a952bd025cb4d49f900b9c68e3d7c525e155296b08457cb9bc6514be2a1d ;; \
         *) exit 1 ;; \
       esac \
    && wget -qO /usr/local/bin/supercronic "https://github.com/aptible/supercronic/releases/download/v0.2.52/supercronic-linux-${arch}" \
    && echo "$sha  /usr/local/bin/supercronic" | sha256sum -c - \
    && chmod 0755 /usr/local/bin/supercronic
COPY --from=artifact /bwkp /usr/local/bin/bwkp
COPY --chmod=0755 build/bwkp-cron.sh /usr/local/bin/bwkp-cron
ENV SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt TZ=UTC
USER 1000:1000
ENTRYPOINT ["/usr/local/bin/bwkp-cron"]

FROM scratch AS runtime
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /src/dist/bwkp /bwkp
ENV SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt
ENTRYPOINT ["/bwkp"]
