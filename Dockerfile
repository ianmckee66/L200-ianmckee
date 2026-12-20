FROM golang:1.26 AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/culturecraft ./cmd/culturecraft

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=builder /out/culturecraft /app/culturecraft
COPY --from=builder /src/data /app/data

EXPOSE 8080
ENTRYPOINT ["/app/culturecraft", "web", "api", "webui", "-port", "8080"]
