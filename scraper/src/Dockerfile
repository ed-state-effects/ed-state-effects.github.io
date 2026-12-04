FROM golang:1.27.3-alpine3.24 AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 \
    GOOS=linux \
    GOARCH=amd64 \
    go build \
    -trimpath \
    -ldflags="-s -w" \
    -o /app/scraper .


FROM alpine:3.24.3 AS scraper

RUN apk add --no-cache tzdata

ARG USER_ID
ARG GROUP_ID

RUN addgroup -S --gid ${GROUP_ID} grouprun && adduser --uid ${USER_ID} -S -G grouprun userrun

WORKDIR /app

COPY --from=builder /app /app

USER userrun

ENTRYPOINT ["/app/scraper"]
