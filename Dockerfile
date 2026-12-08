FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w" -o /out/ipmeld ./cmd/ipmeld

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata \
 && mkdir -p /data
COPY --from=build /out/ipmeld /usr/local/bin/ipmeld
ENV IPMELD_ADDR=:8080 \
    IPMELD_DATA_DIR=/data
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["ipmeld"]
