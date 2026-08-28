FROM golang:1.27.0-bookworm AS builder

WORKDIR /src

ARG GOPROXY=https://proxy.golang.org|https://goproxy.cn|direct
ENV GOPROXY=${GOPROXY}

COPY go.mod go.sum ./

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go mod download

COPY . .

ENV CGO_ENABLED=0 GOOS=linux

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    mkdir -p /out && \
    go build -trimpath -ldflags="-s -w" \
        -o /out/flashsale-api ./api && \
    go build -trimpath -ldflags="-s -w" \
        -o /out/user-rpc ./services/user/rpc && \
    go build -trimpath -ldflags="-s -w" \
        -o /out/product-rpc ./services/product/rpc && \
    go build -trimpath -ldflags="-s -w" \
        -o /out/flashsale-rpc ./services/seckill/rpc

FROM gcr.io/distroless/static-debian12:nonroot AS runtime

WORKDIR /app

COPY --from=builder /out/ /app/bin/
COPY --from=builder /src/deploy/config/ /app/config/

USER 65532:65532

CMD ["/app/bin/flashsale-api", "-f", "/app/config/api.yaml"]
