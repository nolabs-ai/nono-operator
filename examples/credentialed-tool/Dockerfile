FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY main.go .
RUN CGO_ENABLED=0 go build -trimpath -o /list-models main.go

FROM buildpack-deps:bookworm-curl@sha256:cd11f7acb225fde8cc209fcd43d870a61a0a77cddaa7928c7f8a849ebf1c6387
COPY --from=build /list-models /usr/local/bin/list-models
