FROM golang:1.25.1-bookworm AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download
COPY services/api/ services/api/
ARG VERSION=dev
RUN go build -trimpath -buildvcs=false \
    -ldflags="-s -w -X github.com/joelabx/mars/services/api/internal/buildinfo.Version=${VERSION}" \
    -o /out/api ./services/api/cmd/api

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/api /usr/local/bin/api
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/api"]
CMD ["serve"]
