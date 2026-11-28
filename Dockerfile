# ---------- 1. admin console (React + Vite) ----------
FROM node:22-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json* ./
RUN npm install --no-audit --no-fund
COPY web/ ./
RUN npm run build

# ---------- 2. Go binaries ----------
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/worker ./cmd/worker

# ---------- 3. runtime ----------
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata \
 && adduser -D -u 10001 app
WORKDIR /app
COPY --from=build /out/ /app/
COPY templates ./templates
COPY --from=web /web/dist ./web/dist
RUN mkdir -p /app/data && chown -R app:app /app
USER app

ENV APP_ENV=prod \
    APP_ADDR=:8080 \
    TEMPLATES_DIR=/app/templates \
    ADMIN_DIST_DIR=/app/web/dist

EXPOSE 8080
CMD ["/app/server"]
