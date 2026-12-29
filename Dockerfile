FROM golang:1.27-alpine AS builder

WORKDIR /build

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o mtproxy-panel .

# ── Runtime ──
FROM alpine:3.25

RUN apk add --no-cache docker-cli docker-cli-buildx ca-certificates git python3 py3-pip

WORKDIR /app

COPY --from=builder /build/bot/requirements.txt ./bot/requirements.txt
RUN pip3 install --no-cache-dir --break-system-packages -r bot/requirements.txt

COPY --from=builder /build/mtproxy-panel .
COPY --from=builder /build/templates ./templates
COPY --from=builder /build/static ./static
COPY --from=builder /build/bot ./bot
RUN mkdir -p /app/data

COPY --from=builder /build/entrypoint.sh .
RUN chmod +x entrypoint.sh

EXPOSE 8080 80 443

ENTRYPOINT ["./entrypoint.sh"]
