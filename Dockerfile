FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /geokeep . && mkdir /data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /geokeep /geokeep
COPY --from=build --chown=nonroot:nonroot /data /data
VOLUME /data
EXPOSE 8733
ENTRYPOINT ["/geokeep", "-addr", "0.0.0.0:8733", "-data", "/data", "-no-open"]
