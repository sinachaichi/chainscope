FROM golang:1.13.15-alpine3.12 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /chainscope ./cmd/chainscope

FROM alpine:3.12
RUN apk add --no-cache ca-certificates && adduser -D -H app
COPY --from=build /chainscope /usr/local/bin/chainscope
USER app
EXPOSE 7070
ENTRYPOINT ["chainscope"]
CMD ["serve"]
