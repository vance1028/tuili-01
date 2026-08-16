# syntax=docker/dockerfile:1

# ---- build ----
FROM golang:1.22 AS build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
ENV CGO_ENABLED=0
RUN go build -trimpath -ldflags="-s -w" -o /out/tuili ./cmd/tuili

# ---- verify ----
FROM golang:1.22 AS verify
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN test -z "$(gofmt -l .)" || (gofmt -l . && exit 1)
RUN go vet ./...
RUN go test ./... -count=1

# ---- runtime ----
FROM scratch AS runtime
COPY --from=build /out/tuili /tuili
EXPOSE 8810
USER 65532:65532
ENTRYPOINT ["/tuili"]
CMD ["overview"]
