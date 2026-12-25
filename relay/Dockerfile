# VNVR Relay image. Build: docker build -t vnvr-relay .
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/vnvr-relay ./cmd/vnvr-relay && mkdir -p /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/vnvr-relay /vnvr-relay
# TURN usage per Hub (USAGE_FILE); a named volume takes this owner.
COPY --from=build --chown=nonroot:nonroot /out/data /data
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/vnvr-relay"]
