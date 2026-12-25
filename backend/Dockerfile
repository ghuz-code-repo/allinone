FROM golang:1.24-alpine AS build
WORKDIR /src
ENV GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# time zone database is embedded via the time/tzdata import, no OS packages needed
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server \
 && mkdir -p /out/data/files

FROM alpine:3.20
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/server /app/server
COPY --from=build --chown=65534:65534 /out/data /data
USER 65534:65534
ENV FILES_DIR=/data/files HTTP_ADDR=:8080
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/app/server"]
