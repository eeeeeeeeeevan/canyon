# docker build -t canyon .
# docker run -d --name canyon -p 6380:6380 -v canyon-config:/config -v canyon-data:/data canyon
FROM golang:1.26.2-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/canyon ./cmd/canyon

FROM alpine:3.23

RUN addgroup -S canyon && adduser -S -G canyon canyon \
    && mkdir -p /config /data \
    && chown -R canyon:canyon /config /data

COPY --from=build /out/canyon /usr/local/bin/canyon

USER canyon
EXPOSE 6380
VOLUME ["/config", "/data"]

ENTRYPOINT ["canyon"]
CMD ["-c", "/config/config.toml", "-d", "/data/db.canyon"]
