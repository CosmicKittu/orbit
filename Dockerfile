# The copy on the web. The laptop doesn't use this; see docs/copy.md.
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web ./
RUN npm run build

FROM golang:1.27-alpine AS go
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
COPY --from=web /src/web/out internal/webui/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=copy" -o /orbit ./cmd/orbit

FROM alpine:3
RUN apk add --no-cache ca-certificates && adduser -D orbit
USER orbit
COPY --from=go /orbit /usr/local/bin/orbit
CMD ["orbit", "serve-copy"]
