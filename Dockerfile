FROM golang:1.17.5-alpine3.15 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /chainscope ./cmd/chainscope

FROM alpine:3.15
RUN apk add --no-cache ca-certificates && adduser -D -H app
COPY --from=build /chainscope /usr/local/bin/chainscope
USER app
EXPOSE 7070
ENTRYPOINT ["chainscope"]
CMD ["serve"]
