FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /bin/uchet-trat .

FROM alpine:3.22
RUN apk add --no-cache ca-certificates && addgroup -S app && adduser -S -G app app
WORKDIR /app
RUN mkdir -p /data && chown app:app /data
COPY --from=build /bin/uchet-trat /usr/local/bin/uchet-trat
ENV PORT=8080 DB_PATH=/data/expenses.db
EXPOSE 8080
VOLUME ["/data"]
USER app
ENTRYPOINT ["/usr/local/bin/uchet-trat"]
