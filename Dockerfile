FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN go mod tidy
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /server ./cmd/server
FROM alpine:3.22
RUN addgroup -S app && adduser -S -G app app && mkdir /data && chown app:app /data
USER app
COPY --from=build /server /server
ENV LISTEN_ADDR=0.0.0.0:8080 DB_PATH=/data/assistant.db
EXPOSE 8080
ENTRYPOINT ["/server"]
