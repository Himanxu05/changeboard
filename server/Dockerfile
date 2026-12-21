FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/changeboard-api ./cmd/api && \
    CGO_ENABLED=0 go build -o /out/changeboard-seed ./cmd/seed

FROM alpine:3.21
RUN adduser -D -u 10001 app
WORKDIR /app
COPY --from=build /out/changeboard-api /app/changeboard-api
COPY --from=build /out/changeboard-seed /app/changeboard-seed
USER app
EXPOSE 4000
HEALTHCHECK --interval=10s --timeout=3s --retries=3 CMD wget -qO- http://127.0.0.1:4000/health || exit 1
CMD ["/app/changeboard-api"]
