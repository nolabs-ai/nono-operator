FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY api ./api
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -o /out/nono-operator ./cmd/operator

FROM scratch
COPY --from=build /out/nono-operator /nono-operator
USER 65532:65532
ENTRYPOINT ["/nono-operator"]
