FROM golang:1.25.12-alpine AS build
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /stayops-api ./cmd/api

FROM gcr.io/distroless/static-debian12
COPY --from=build /stayops-api /stayops-api
EXPOSE 8080
ENTRYPOINT ["/stayops-api"]
