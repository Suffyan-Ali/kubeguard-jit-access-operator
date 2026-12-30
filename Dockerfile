FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY operator/ ./operator/
RUN CGO_ENABLED=0 GOTOOLCHAIN=local GOPROXY=off go build -trimpath -buildvcs=false -ldflags="-s -w" -o /kubeguard ./operator
FROM scratch
COPY --from=build /kubeguard /kubeguard
USER 65532:65532
ENTRYPOINT ["/kubeguard"]
