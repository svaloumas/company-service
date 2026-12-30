# Tools for running the tests. The code is mounted, see compose.yaml.
FROM golang:1.27.5-alpine3.25 AS test
# The race detector needs a C compiler.
RUN apk add --no-cache gcc musl-dev
WORKDIR /src

FROM golang:1.27.5-alpine3.25 AS build
WORKDIR /src
# Download the dependencies first, so that Docker reuses them when only the code changes.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /company-service ./cmd/company-service

FROM alpine:3.25 AS production
WORKDIR /app
COPY config.yaml ./
COPY --from=build /company-service ./
# The user "nobody". Kubernetes needs the number to check that it is not root.
USER 65534
ENTRYPOINT ["./company-service"]
CMD ["serve"]
