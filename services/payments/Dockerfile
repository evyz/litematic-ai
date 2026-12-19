FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod main.go ./
RUN CGO_ENABLED=0 go build -o /payments .
FROM scratch
COPY --from=build /payments /payments
USER 65534
ENTRYPOINT ["/payments"]
