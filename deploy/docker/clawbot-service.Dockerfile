FROM golang:1.25-bookworm AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/clawbot-service .

FROM gcr.io/distroless/static-debian12:nonroot

WORKDIR /app
COPY --from=builder /out/clawbot-service /app/clawbot-service
ENV HOME=/data \
    WECLAW_API_ADDR=0.0.0.0:18011 \
    WECLAW_DEFAULT_AGENT=fortuneclaw
VOLUME ["/data/.weclaw"]
EXPOSE 18011
ENTRYPOINT ["/app/clawbot-service", "start", "-f"]
