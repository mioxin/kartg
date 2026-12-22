# syntax=docker/dockerfile:1

FROM golang:1.27.4-alpine AS backend
WORKDIR /src

RUN apk add --no-cache git make protoc protobuf-dev build-base ca-certificates
COPY go.mod ./
RUN go mod download
COPY . .
RUN go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.11 && \
    go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.1 && \
    go install github.com/grpc-ecosystem/grpc-gateway/v2/protoc-gen-grpc-gateway@v2.28.0 && \
    go install github.com/grpc-ecosystem/grpc-gateway/v2/protoc-gen-openapiv2@v2.28.0
ENV PATH=/go/bin:${PATH}
RUN test -f /usr/include/google/protobuf/empty.proto
RUN make gen
ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_DATE=unknown
RUN CGO_ENABLED=1 GOOS=linux go build -trimpath -ldflags="-X main.version=${VERSION} -X main.commit=${COMMIT} -X main.buildDate=${BUILD_DATE}" -o /out/kartg-server ./cmd/server

FROM node:22-alpine AS frontend
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
COPY --from=backend /src/web/src/api/version.ts ./src/api/version.ts
ARG VERSION=dev
RUN VITE_APP_VERSION="$VERSION" npm run build

FROM alpine:3.20
WORKDIR /app

RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -S -g 10001 kartg && \
    adduser -S -D -H -u 10001 -G kartg kartg && \
    mkdir -p /app/data /app/web && \
    chown -R kartg:kartg /app

COPY --from=backend /out/kartg-server /app/kartg-server
COPY --from=frontend /src/web/dist/ /app/web/

ENV DB_PATH=/app/data/kartg.db \
    HTTP_PORT=8080 \
    GRPC_PORT=50051 \
    LOG_LEVEL=info \
    WEB_ROOT=/app/web \
    KARTG_ENV=production

USER 10001:10001
EXPOSE 8080

ENTRYPOINT ["/app/kartg-server"]
