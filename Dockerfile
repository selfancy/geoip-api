FROM --platform=$BUILDPLATFORM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY ["cmd", "./cmd"]
COPY ["internal", "./internal"]
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags='-s -w' -o /out/geoip-api ./cmd/geoip-api

# Both target architectures use the same database files.
FROM --platform=$BUILDPLATFORM alpine:3.21 AS databases
ARG GEOIP_DOWNLOAD_DATABASES=true
ARG GEOIP_ASN_DB_URL=https://github.com/P3TERX/GeoLite.mmdb/releases/latest/download/GeoLite2-ASN.mmdb
ARG GEOIP_CITY_DB_URL=https://github.com/P3TERX/GeoLite.mmdb/releases/latest/download/GeoLite2-City.mmdb
ARG GEOIP_COUNTRY_DB_URL=https://github.com/P3TERX/GeoLite.mmdb/releases/latest/download/GeoLite2-Country.mmdb
RUN apk add --no-cache curl
RUN mkdir -p /out/data && \
    if [ "$GEOIP_DOWNLOAD_DATABASES" = "true" ]; then \
      curl --fail --location --retry 5 --retry-all-errors --silent --show-error -o /out/data/GeoLite2-ASN.mmdb "$GEOIP_ASN_DB_URL" && \
      curl --fail --location --retry 5 --retry-all-errors --silent --show-error -o /out/data/GeoLite2-City.mmdb "$GEOIP_CITY_DB_URL" && \
      curl --fail --location --retry 5 --retry-all-errors --silent --show-error -o /out/data/GeoLite2-Country.mmdb "$GEOIP_COUNTRY_DB_URL"; \
    fi

FROM --platform=$BUILDPLATFORM alpine:3.21 AS runtime-assets
RUN apk add --no-cache ca-certificates tzdata

FROM scratch
ARG GEOIP_DB_CHECKSUMS=unknown
LABEL org.opencontainers.image.geoip-database-checksums=$GEOIP_DB_CHECKSUMS
WORKDIR /app
COPY --from=build /out/geoip-api /app/geoip-api
COPY --from=databases --chown=65532:65532 /out/data /app/data
COPY --from=runtime-assets /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=runtime-assets /usr/share/zoneinfo /usr/share/zoneinfo
ENV TZ=Asia/Shanghai
USER 65532:65532
EXPOSE 3000
ENTRYPOINT ["/app/geoip-api"]
