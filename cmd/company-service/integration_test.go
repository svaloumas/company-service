package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/svaloumas/company-service/internal/config"
	"github.com/svaloumas/company-service/internal/httpx"
	"github.com/svaloumas/company-service/internal/outbox"
	"github.com/svaloumas/company-service/internal/postgres/pgtest"
)

// kafkaBroker is the Kafka of "make up". TEST_KAFKA_BROKER can point to another.
var kafkaBroker = cmp.Or(os.Getenv("TEST_KAFKA_BROKER"), "localhost:9092")

const (
	companiesPath = "/api/v1/companies"
	loginBody     = `{"email": "stef@example.com", "password": "correct password"}`
)

type companyBody struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Employees   int    `json:"employees"`
	Registered  bool   `json:"registered"`
	Type        string `json:"type"`
	Version     int    `json:"version"`
}

type companyEvent struct {
	ID      string      `json:"event_id"`
	Type    string      `json:"type"`
	Company companyBody `json:"company"`
}

// TestWholeService sends requests to the real handlers and reads the events
// from Kafka, with a database and a topic of its own.
func TestWholeService(t *testing.T) {
	handler, consumer := setUpService(t)

	t.Run("a company cannot be created without a token", func(t *testing.T) {
		send(t, handler, "", "POST", companiesPath, `{}`, http.StatusUnauthorized, nil)
	})

	t.Run("a logged in user can create, patch and delete a company, and Kafka gets an event for each change", func(t *testing.T) {
		var login struct {
			AccessToken string `json:"access_token"`
		}
		send(t, handler, "", "POST", "/api/v1/login", loginBody, http.StatusOK, &login)
		token := login.AccessToken

		var created companyBody
		send(t, handler, token, "POST", companiesPath,
			`{"name": "test-company", "description": "first", "employees": 10, "registered": true, "type": "Sole Proprietorship"}`,
			http.StatusCreated, &created)
		want := companyBody{
			ID: created.ID, Name: "test-company", Description: "first", Employees: 10,
			Registered: true, Type: "Sole Proprietorship", Version: 1,
		}
		if created != want {
			t.Errorf("created %+v, want %+v", created, want)
		}
		companyPath := companiesPath + "/" + created.ID

		var patched companyBody
		send(t, handler, token, "PATCH", companyPath, `{"employees": 12}`, http.StatusOK, &patched)
		want.Employees, want.Version = 12, 2
		if patched != want {
			t.Errorf("patched %+v, want %+v", patched, want)
		}

		var read companyBody
		send(t, handler, "", "GET", companyPath, "", http.StatusOK, &read) // no token needed
		if read != want {
			t.Errorf("read %+v, want %+v", read, want)
		}

		send(t, handler, token, "DELETE", companyPath, "", http.StatusNoContent, nil)
		send(t, handler, "", "GET", companyPath, "", http.StatusNotFound, nil)

		deleted := want
		deleted.Version = 3
		wantEvents(t, consumer, created.ID, []companyEvent{
			{Type: "company.created", Company: created},
			{Type: "company.updated", Company: patched},
			{Type: "company.deleted", Company: deleted},
		})
	})
}

// setUpService connects everything like serve does, with a user that can log in.
// It returns the handler of the API and a consumer of the events.
func setUpService(t *testing.T) (http.Handler, *kgo.Client) {
	t.Helper()

	pool, _ := pgtest.Start(t)
	topic, consumer := createTopic(t)
	cfg := config.Config{
		JWT:   config.JWT{Secret: strings.Repeat("s", 32), Issuer: "test", Audience: "test", TTL: time.Minute},
		Kafka: config.Kafka{Brokers: []string{kafkaBroker}, Topic: topic},
	}

	authService, err := newAuthService(pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := authService.CreateUser(t.Context(), "stef@example.com", "correct password"); err != nil {
		t.Fatal(err)
	}

	publisher, err := outbox.NewKafkaPublisher(cfg.Kafka)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(publisher.Close)

	var relay sync.WaitGroup
	relay.Go(func() { outbox.NewRelay(pool, publisher).Run(t.Context()) })
	t.Cleanup(relay.Wait)

	// The timeout is long, because bcrypt is slow with the race detector.
	return httpx.Middleware(registerRoutes(pool, authService), 30*time.Second), consumer
}

// createTopic creates a topic that is deleted when the test ends.
func createTopic(t *testing.T) (string, *kgo.Client) {
	t.Helper()

	topic := "test-" + rand.Text()
	client, err := kgo.NewClient(kgo.SeedBrokers(kafkaBroker), kgo.ConsumeTopics(topic))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	admin := kadm.NewClient(client)
	if _, err := admin.CreateTopic(ctx, 3, 1, nil, topic); err != nil {
		t.Fatalf("Kafka is not reachable, run \"make up\" first: %v", err)
	}
	t.Cleanup(func() {
		// t.Context() is already cancelled here.
		if _, err := admin.DeleteTopic(context.Background(), topic); err != nil {
			t.Error(err)
		}
	})
	return topic, client
}

// send makes a request, checks the status and decodes the response into dst.
func send(t *testing.T, handler http.Handler, token, method, path, body string, wantStatus int, dst any) {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != wantStatus {
		t.Fatalf("%s %s: got %d %s, want %d", method, path, rec.Code, rec.Body, wantStatus)
	}
	if dst != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), dst); err != nil {
			t.Fatalf("%s %s: decode %s: %v", method, path, rec.Body, err)
		}
	}
}

// wantEvents waits for the events and checks their key, content and order.
func wantEvents(t *testing.T, consumer *kgo.Client, key string, want []companyEvent) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	var got []companyEvent
	seen := map[string]bool{} // an event can arrive twice
	for len(got) < len(want) {
		fetches := consumer.PollFetches(ctx)
		if ctx.Err() != nil {
			t.Fatalf("got only these events in time: %+v\nwant %+v", got, want)
		}
		for _, record := range fetches.Records() {
			var event companyEvent
			if err := json.Unmarshal(record.Value, &event); err != nil {
				t.Fatalf("decode %s: %v", record.Value, err)
			}
			if string(record.Key) != key {
				t.Errorf("got key %s, want %s", record.Key, key)
			}
			if !seen[event.ID] {
				seen[event.ID] = true
				event.ID = "" // random, so it cannot be compared
				got = append(got, event)
			}
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("got events  %+v\nwant events %+v", got, want)
	}
}
