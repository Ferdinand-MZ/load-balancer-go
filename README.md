# load-balancer-go

A lightweight HTTP load balancer written in Go. Distributes incoming requests across multiple backend instances using a round-robin strategy with active health checking — built to sit in front of a Spring Cloud API Gateway (or any HTTP backend).

---

## How it works

```
Client
  └─► :8090  (load balancer)
        ├─ health check → backend A (:4004)  ✓  → proxy request
        ├─ health check → backend B (:4007)  ✓  → proxy request
        └─ health check → backend C (:4008)  ✗  → skip, try next
```

On every incoming request the load balancer:

1. Picks the current backend from the rotation
2. Hits its `/actuator/health` endpoint to confirm it's alive
3. If healthy — proxies the full request (preserving path, headers, and `Host`) and rotates the list for the next call
4. If unhealthy — skips it, rotates, and tries the next one
5. If all backends are down — returns `503 Service Unavailable`

The endpoint list is rotated with a mutex-protected shuffle, making the round-robin safe for concurrent requests.

---

## Architecture

```
┌─────────────────────────────────────────────────────┐
│              load-balancer-go (:8090)               │
│                                                     │
│  router.HandleFunc("/", handleRequest)              │
│       │                                             │
│       ▼                                             │
│  for each backend in rotation:                      │
│    testServer() → GET /actuator/health              │
│    if 200 OK → ReverseProxy + Shuffle()             │
│    else      → Shuffle(), try next                  │
└─────────────┬───────────────────────────────────────┘
              │  httputil.ReverseProxy (preserves Host)
    ┌─────────┼──────────────────────┐
    ▼         ▼                      ▼
 :4004      :4007                 :4008
(Spring Cloud API Gateway instances)
```

---

## Project structure

```
load-balancer-go/
├── main.go                  # Entry point — calls MakeLoadBalancer()
├── loadbalancer/
│   └── loadbalancer.go      # All load balancer logic
└── go.mod                   # Module: load-balancer-go, Go 1.25
```

---

## Configuration

Backend URLs are defined at the top of `loadbalancer/loadbalancer.go`:

```go
var backendURLs = []string{
    "http://localhost:4004", // primary instance
    "http://localhost:4007",
    "http://localhost:4008",
}
```

The load balancer itself listens on `:8090`. Change the `Addr` field in `MakeLoadBalancer()` to use a different port.

Health checks call `GET {backend}/actuator/health` — the standard Spring Boot Actuator endpoint. If your backends expose a different health route, update `testServer()` accordingly.

---

## Getting started

### Prerequisites

- Go 1.21+
- One or more running backend instances (Spring Cloud API Gateway or any HTTP server with a health endpoint)

### Run

```bash
go run main.go
```

The load balancer starts on port `8090`:

```
Load balancer running on :8090
```

### Build

```bash
go build -o load-balancer ./...
./load-balancer
```

---

## Key design decisions

**Round-robin via list rotation** — instead of tracking an index, the head of the slice is moved to the tail after each request (`Shuffle()`). Simple and avoids index-out-of-bounds edge cases.

**Per-request health checks** — every request probes the chosen backend before proxying. This means unhealthy nodes are detected immediately rather than on a polling interval, at the cost of one extra HTTP call per request.

**Host header preservation** — the reverse proxy's `Director` function explicitly sets `req.Host` to the backend's host. This matters for Spring Cloud Gateway, which uses the `Host` header for routing rules.

**Mutex on endpoint list** — both `Shuffle()` and `Current()` hold the mutex, so concurrent goroutines (one per incoming request) can't race on the slice.

---

## Limitations & possible improvements

- Health checks are synchronous and add latency on every request — a background health-check goroutine with a cached status would be faster
- No retry on proxy failure (network error after the health check passes)
- Backend list is hardcoded — no config file or environment variable support yet
- No weighted routing or least-connections strategy
- No TLS support on the listener side
