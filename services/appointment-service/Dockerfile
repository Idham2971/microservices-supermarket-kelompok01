FROM golang:alpine AS builder
WORKDIR /app
ENV GOTOOLCHAIN=auto
COPY . .
RUN go mod tidy && go mod download && CGO_ENABLED=0 GOOS=linux go build -o /app/service .

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=builder /app/service /app/service
EXPOSE 8080 8081 50051 9090
ENTRYPOINT ["/app/service"]
