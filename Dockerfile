FROM golang:1.24-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -o /hamcache ./cmd/hamcache

FROM node:22-alpine AS web-builder
WORKDIR /web
COPY web/package.json ./
RUN npm install --no-audit --no-fund
COPY web ./
RUN npm run build

FROM alpine:3.21
WORKDIR /app
COPY --from=go-builder /hamcache /usr/local/bin/hamcache
COPY --from=web-builder /web/dist /app/web/dist
VOLUME ["/data"]
EXPOSE 4873
ENTRYPOINT ["hamcache"]
CMD ["start", "--addr", "0.0.0.0:4873", "--data", "/data", "--web-dist", "/app/web/dist"]
