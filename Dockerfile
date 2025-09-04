# syntax=docker/dockerfile:1

# Build stage
FROM golang:1.25-alpine AS builder

WORKDIR /app

RUN apk add --no-cache git build-base

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -o server .

# Final stage
FROM alpine:3.19

WORKDIR /app

RUN apk add --no-cache aria2 bash

COPY --from=builder /app/server ./
COPY entrypoint.sh aria.sh credentials.json /app/
COPY /app/smtpclient/templates /app/smtpclient/templates
RUN chmod +x entrypoint.sh && chmod +x aria.sh

EXPOSE 3000

ENTRYPOINT ["./entrypoint.sh"]
