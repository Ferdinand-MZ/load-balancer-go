package loadbalancer

import (
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync"
)

// Points to your Spring Cloud API Gateway
var backendURLs = []string{
	"http://localhost:4004", // primary API Gateway instance
	
	// add more instances here for true load balancing
	"http://localhost:4007",
	"http://localhost:4008",
}

type Endpoints struct {
	mu   sync.Mutex
	List []*url.URL
}

// Thread-safe round-robin shuffle
func (e *Endpoints) Shuffle() {
	e.mu.Lock()
	defer e.mu.Unlock()
	temp := e.List[0]
	e.List = e.List[1:]
	e.List = append(e.List, temp)
}

// Get current active endpoint (thread-safe)
func (e *Endpoints) Current() *url.URL {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.List[0]
}

type LoadBalancer struct {
	endpoints *Endpoints
}

func MakeLoadBalancer() {
	ep := &Endpoints{}

	// Register all API Gateway backend URLs
	for _, rawURL := range backendURLs {
		parsed, err := url.Parse(rawURL)
		if err != nil {
			log.Fatalf("Invalid URL %s: %v", rawURL, err)
		}
		ep.List = append(ep.List, parsed)
	}

	lb := &LoadBalancer{endpoints: ep}

	router := http.NewServeMux()
	server := http.Server{
		Addr:    ":8090", // load balancer listens here
		Handler: router,
	}

	// Catch-all: forward ALL paths to API Gateway
	// This preserves /auth/**, /api/patients/**, /api-docs/** etc.
	router.HandleFunc("/", lb.handleRequest)

	log.Println("Load balancer running on :8090")
	log.Fatal(server.ListenAndServe())
}

func (lb *LoadBalancer) handleRequest(w http.ResponseWriter, r *http.Request) {
	// Find a healthy backend
	for i := 0; i < len(lb.endpoints.List); i++ {
		current := lb.endpoints.Current()

		if testServer(current.String()) {
			proxy := httputil.NewSingleHostReverseProxy(current)

			// Preserve original Host header for Spring Cloud Gateway routing
			proxy.Director = func(req *http.Request) {
				req.URL.Scheme = current.Scheme
				req.URL.Host = current.Host
				req.Host = current.Host
			}

			lb.endpoints.Shuffle() // rotate for next request
			proxy.ServeHTTP(w, r)
			return
		}

		log.Printf("Backend %s is unhealthy, trying next...", current.String())
		lb.endpoints.Shuffle()
	}

	http.Error(w, "All backends unavailable", http.StatusServiceUnavailable)
}

func testServer(endpoint string) bool {
	resp, err := http.Get(endpoint + "/actuator/health") // Spring Boot health check
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}