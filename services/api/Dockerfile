FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /api .

FROM alpine:3.25
COPY --from=build /api /api
USER nobody
EXPOSE 8080
ENTRYPOINT ["/api"]
