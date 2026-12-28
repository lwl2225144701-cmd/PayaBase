# Stage 1: Build Vite React SPA
FROM node:22-alpine AS web-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json* ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Stage 2: Build static zero-CGO Go binary with embedded SPA
FROM golang:1.24-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY --from=web-builder /src/internal/webui/dist ./internal/webui/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/payabase ./cmd/payabase

# Stage 3: Minimal runtime image (~25 MB)
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
ENV TZ=Asia/Shanghai
ENV PAYABASE_ADDR=0.0.0.0:8080
ENV PAYABASE_DATA_DIR=/data
WORKDIR /app
COPY --from=go-builder /out/payabase /app/payabase
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["/app/payabase"]
