# Build stage
FROM golang:1.23-alpine AS builder
WORKDIR /build
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o quiz-app .

# Run stage
FROM alpine:3.19
RUN apk add --no-cache tzdata ca-certificates
WORKDIR /app
COPY --from=builder /build/quiz-app .
COPY frontend/ ./frontend/
RUN mkdir -p uploads
EXPOSE 8080
CMD ["./quiz-app"]
