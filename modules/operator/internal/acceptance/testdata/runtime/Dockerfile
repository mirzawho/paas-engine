FROM golang:1.27.3 AS build
WORKDIR /src
COPY main.go ./main.go
ARG TARGETARCH=arm64
RUN GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w -buildid=" -o /runtime ./main.go

FROM scratch
COPY --from=build /runtime /runtime
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/runtime"]
