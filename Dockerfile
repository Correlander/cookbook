FROM golang:1.27-alpine AS build
WORKDIR /src/cookbook-back-end
COPY cookbook_back-end/go.mod cookbook_back-end/go.sum ./
RUN go mod download
COPY cookbook_back-end/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/cookbook .

FROM alpine:3.25
RUN apk add --no-cache ca-certificates tzdata wget vips-tools vips-heif && addgroup -S cookbook && adduser -S -G cookbook cookbook && mkdir -p /data && chown cookbook:cookbook /data
COPY --from=build /out/cookbook /usr/local/bin/cookbook
USER cookbook
ENV COOKBOOK_ADDR=0.0.0.0:8000 COOKBOOK_DATABASE=/data/cookbook.db
EXPOSE 8000
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 CMD wget -qO- http://127.0.0.1:8000/healthz >/dev/null || exit 1
ENTRYPOINT ["/usr/local/bin/cookbook"]
