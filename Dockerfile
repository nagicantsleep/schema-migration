FROM golang:1.21-alpine AS builder

WORKDIR /app

RUN apk add --no-cache git

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o migrate ./cmd/migrate

FROM alpine:latest

RUN apk --no-cache add ca-certificates tzdata

WORKDIR /root/

COPY --from=builder /app/migrate .
COPY --from=builder /app/config/config.yaml.example ./config/config.yaml.example

RUN mkdir -p logs

ENV TZ=UTC

EXPOSE 8080

CMD ["./migrate", "server", "--mode", "all"]
