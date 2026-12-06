FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
COPY web web
RUN CGO_ENABLED=0 go build -trimpath -o /server ./cmd/server
RUN mkdir /files
FROM scratch
COPY --from=build --chown=65532:65532 /files /files
COPY --from=build /server /server
USER 65532
ENTRYPOINT ["/server"]
