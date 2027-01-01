FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY api ./api
COPY cmd ./cmd
COPY internal ./internal
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -o /out/nono-operator ./cmd/operator

FROM scratch
LABEL org.opencontainers.image.source="https://github.com/nolabs-ai/nono-operator"
COPY --from=build /out/nono-operator /nono-operator
USER 65532:65532
ENTRYPOINT ["/nono-operator"]
