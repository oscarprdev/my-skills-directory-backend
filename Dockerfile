FROM golang:1.27-alpine AS builder
WORKDIR /build
COPY go.* ./
COPY backend ./backend
COPY internal ./internal
RUN cd backend && go build -o server ./cmd/server

FROM alpine:latest
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=builder /build/backend/server .
COPY skills ./skills
EXPOSE 8787
CMD ["./server"]
