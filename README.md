# Company Service

A REST service to create, read, update and delete companies. It stores data in PostgreSQL and publishes an event to Kafka for every change.

## Running the project

You need Docker and `make`.

**1. Create the settings file.** The values work as they are for local use.

```sh
cp .env.example .env
```

**2. Start everything.** This builds the service, starts it with PostgreSQL and Kafka, and applies the database migrations.

```sh
make up
```

The service is ready at `http://localhost:8080` when the command ends. Next, [create a user and a company](#usage).

**Other commands:**

```sh
make logs    # follow the logs of the service
make down    # stop everything and keep the data
make reset   # stop everything and delete all data
```

## Usage

The full request and response schemas are in [openapi.yaml](openapi.yaml).

**1. Create a user.** There is no public registration, so users are added from the command line. The password needs at least 12 characters. It is read from standard input and is visible while you type.

```sh
make create-user EMAIL=stef@example.com
```

This command is meant for development. A real product would have a create user endpoint or use an identity provider.

**2. Log in.** The token is valid for 15 minutes.

```sh
curl -X POST localhost:8080/api/v1/login \
  -d '{"email": "stef@example.com", "password": "<password>"}'

export TOKEN=<access_token>
```

**3. Create a company.**

```sh
curl -X POST localhost:8080/api/v1/companies \
  -H "Authorization: Bearer $TOKEN" \
  -d '{"name": "test-company", "employees": 10, "registered": true, "type": "Corporations"}'
```

**4. Read, update and delete it.** Reading needs no token.

```sh
curl localhost:8080/api/v1/companies/<id>

curl -X PATCH localhost:8080/api/v1/companies/<id> \
  -H "Authorization: Bearer $TOKEN" \
  -d '{"employees": 12}'

curl -X DELETE localhost:8080/api/v1/companies/<id> \
  -H "Authorization: Bearer $TOKEN"
```

In a PATCH, fields you leave out stay unchanged. Sending `"description": null` clears the description.

**Safe updates.** Every company response has an `ETag` header with its version. Send it back as `If-Match` to update only if nobody else changed the company since you last read it. Otherwise you get a `412` and should read it again.

```sh
curl -X PATCH localhost:8080/api/v1/companies/<id> \
  -H "Authorization: Bearer $TOKEN" \
  -H 'If-Match: "3"' \
  -d '{"employees": 12}'
```

**Errors.** Errors from the endpoints have the same format (RFC 9457). A `400` means that the request could not be understood, and a `422` that some values break a rule:

```json
{
  "title": "Unprocessable Entity",
  "status": 422,
  "detail": "some fields are invalid",
  "errors": [{ "field": "name", "message": "is required" }]
}
```

To report a problem, include the `X-Request-ID` header of the response. It leads to the matching log lines. For a logged in user these also have the `user_id`, so they show who changed a company.

## Internal structure

```
client -> handler -> service -> repository -> PostgreSQL
           (HTTP)    (rules)      (SQL)             |
                                               companies
                                                    |
                                               company_events
                                                    |
                                                  relay -> Kafka
```

A change and its event are saved in the same database transaction, so one never exists without the other. A background relay then polls for unpublished events and sends them to Kafka. If Kafka is down, the API keeps working and the events wait in the table to be processed in the next cycle.

### Events

Events go to the `company.events` topic as `company.created`, `company.updated` and `company.deleted`. Each one carries the full company:

```json
{
  "event_id": "0199b1f0-...",
  "type": "company.updated",
  "occurred_at": "2026-01-15T10:00:00Z",
  "company": { "id": "0199b1e2-...", "version": 4, "name": "test-company", "...": "..." }
}
```

Event guarantees:

- **At-least-once delivery.** An event can arrive twice. The consumer is responsible for deduplicating them by using the `event_id`. Another way is to remember the last `version` of each company and ignore events that are not newer.
- **Order per company.** Messages are keyed by company ID, so events for each company arrive in order. There is no order between companies.

## Configuration

Settings live in `config.yaml` and can be overridden with environment variables, for example `HTTP_ADDR=:9090` for `http.addr`. In Docker, add the variable under `x-service-env` in `compose.yaml`. Use `-config` to load a different file. Secrets are read only from the environment. The service checks its configuration at startup and stops if something is missing or invalid.

## Operations

| Path | Purpose |
|---|---|
| `/livez` | The process is running |
| `/readyz` | The service can reach PostgreSQL |
| `/metrics` | Prometheus metrics |

These paths are for the platform. In production, the gateway should expose only `/api/`.

`/livez` does not check PostgreSQL, because restarting the service would not fix a database problem. `/readyz` does, so traffic stops until the database is back. Neither checks Kafka, because events wait in the outbox while it is down.

The service adds one metric of its own, `outbox_oldest_unsent_seconds`: the age of the oldest event that is still waiting. If it keeps growing, events are not reaching Kafka. It is `NaN` while PostgreSQL is down.

It comes before any other metric because this problem is otherwise easy to miss. The outbox hides it from the clients: requests still succeed and `/readyz` stays green while no event is sent. Other problems already show up in the responses, the health checks or the request logs.

An example alert for Prometheus:

```yaml
- alert: CompanyEventsNotSent
  expr: max(outbox_oldest_unsent_seconds) > 300
  for: 1m
```

## Development

```sh
make test    # run all tests in Docker
make lint    # run the linter (needs golangci-lint)
make fmt     # format the code (needs golangci-lint)
```

After `make up`, the tests also run without Docker, with `go test ./...` or from an editor. If you changed the PostgreSQL settings in `.env`, set `TEST_DATABASE_URL` too.

To debug the service outside Docker, use the variables in `.env` and another port, for example `HTTP_ADDR=:8081`, because the container uses 8080.

## Decisions

| Decision | Reason |
|---|---|
| Standard `net/http` router | It supports methods and path parameters, so no framework is needed |
| Migrations are a separate command, run by the deployment | They finish before the new version starts, and the service needs no rights to change tables |
| Outbox table instead of writing to Kafka directly | A crash between the two writes would lose events |
| One active relay, even with several replicas | Keeps events in order. A PostgreSQL lock picks the active one |
| Relay retries a failed event before sending later ones | Skipping it would break the order for that company |
| Outbox rows are kept after publishing | They are the history of changes |
| The deployment creates the Kafka topic | Its partitions and replicas depend on the environment |
| Soft delete | Keeps the last state of a company. Its name can be used again |
| Names are unique ignoring case | `Test` and `test` would confuse users |
| `If-Match` is optional | Simple clients stay simple, careful ones get protection |

**Assumptions.** The requirements leave these open:

- Any authenticated user can change any company.
- Reading a company is public.
- The server generates company IDs.
- A company has at most 10 million employees.

**Possible next steps.** For production:

- A release pipeline that publishes the image and deploys it, with a protected `main` branch and its own secrets
- A secrets manager, such as HashiCorp Vault, to store, rotate and audit access to the secrets
- TLS and authentication for Kafka
- Login rate limiting
- More metrics, and tracing with OpenTelemetry
- Profiling with `net/http/pprof` on an internal port
- Archiving old outbox rows

For the API:

- Refresh tokens and logout
- Roles, to limit who can change companies
