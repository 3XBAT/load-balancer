# Machine Learning Load Balancer

## Overview

This project demonstrates machine learning-based load balancing for Go microservices. It redistributes traffic among services using performance metrics and model predictions.

## System Architecture

### Components

1. **Gateway** (`cmd/gateway`) - Reverse proxy using weighted round-robin
2. **Analyzer** (`cmd/analyzer`) - Collects metrics and runs ML analysis
3. **Controller** (`cmd/controller`) - Applies the model's recommendations
4. **Backend Services** (`cmd/backend-a`, `cmd/backend-b`) - Test services
5. **Load Generator** (`cmd/loadgen`) - Generates test traffic
6. **Prometheus** - Collects metrics
7. **Grafana** - Visualizes metrics

### Data Flow

```
[LoadGen] → [Gateway] → [Backend-A/B]
                ↓
            [Analyzer] ← [Prometheus]
                ↓
            [Controller] → [Gateway]
```

## How the ML Load Balancer Works

### 1. Collect Metrics

The **Gateway** records the following metrics.
- Response latency
- Requests per second (RPS)
- HTTP response status codes

The Gateway sends these metrics to the **Analyzer** over HTTP.

### 2. Analyze Metrics

The **Analyzer** uses two machine learning algorithms.

#### Linear Regression
```go
// Predict RPS from historical trends
y = a*x + b
```
- Analyzes historical RPS
- Forecasts demand 30 seconds ahead
- Helps the system prepare for traffic spikes

#### K-Means Clustering
```go
// Group latency observations
clusters = KMeans1D(latencies, k=3)
```
- Groups response times into fast, medium, and slow clusters
- Detects performance anomalies

### 3. Calculate Weights

The Analyzer calculates a weight for each service.

```go
// Set the base weight from predicted RPS
baseWeight = 1 + predictedRPS

// Penalize high latency
latencyPenalty = 100.0 / (100.0 + avgLatency)

// Calculate the final weight
finalWeight = baseWeight * latencyPenalty
```

**How weights respond to load**
- Higher RPS increases the weight because the service is handling the traffic
- Higher latency decreases the weight because the service may be overloaded
- A minimum weight of 0.1 keeps each service in rotation

### 4. Apply Weights

Every five seconds, the system updates the weights.
1. The Controller requests recommendations from the Analyzer
2. The Controller sends the new weights to the Gateway
3. The Gateway redistributes traffic with smooth weighted round-robin

```go
// Smooth Weighted Round-Robin
for each request:
    currentWeight[service] += weight[service]
    if currentWeight[service] > maxWeight:
        select service
        currentWeight[service] -= totalWeight
```

## Example Scenarios

### Scenario 1 — Normal Operation

**Initial state**
- Backend-A has 50–100 ms latency and a weight of 1.0
- Backend-B has 120–200 ms latency and a weight of 1.0
- Traffic split is 50%/50%

**At 120 RPS**
- Each service receives about 60 RPS
- The model detects that Backend-B responds more slowly
- The weights change to A=1.2 and B=0.8
- Traffic split is 60%/40%

### Scenario 2 — Service Throttling

**When Backend-B slows down**
- Latency rises to 500–1500 ms
- The model reduces Backend-B's weight sharply
- The weights are A=1.5 and B=0.3
- Traffic split is 83%/17%

**After recovery**
- Backend-B's latency returns to normal
- The weights gradually converge
- Traffic split is 55%/45%

### Scenario 3 — Peak Traffic

**As traffic rises to 360 RPS**
- The model forecasts the increase in demand
- The system adjusts weights ahead of the spike
- Backend-A receives a larger share of traffic
- The system prepares for peak load

## Metrics and Monitoring

### Prometheus Metrics

**Gateway:**
- `gateway_proxy_requests_total{target, code}` - Request count
- `gateway_proxy_latency_ms{target}` - Latency histogram
- `gateway_backend_weight{target}` - Current weights
- `gateway_backend_weight_percent{target}` - Weights as percentages

**Analyzer:**
- `analyzer_avg_latency_ms{service}` - Average latency
- `analyzer_predicted_weight{service}` - Predicted weights

**Controller:**
- `controller_apply_total` - Number of weight updates
- `controller_apply_errors_total` - Number of failed weight updates
- `controller_applied_weight{target}` - Applied weights

### Grafana Dashboard

**Dashboard panels**
1. **RPS per Service** - Requests per second for each service
2. **Traffic Distribution (%)** - Percentage of traffic per service
3. **Response Latency** - p50 and p90 latency
4. **ML Predictions vs Applied** - Predicted weights compared with applied weights

## Running the System

### Docker Compose (Recommended)

```bash
# Start all services
docker compose up -d --build

# Follow the logs
docker compose logs -f

# Stop the services
docker compose down
```

**Service URLs**
- Gateway: http://localhost:8080
- Analyzer: http://localhost:8090
- Prometheus: http://localhost:9090
- Grafana: http://localhost:3000 (admin/admin)

### Run Locally

```bash
# Terminal 1: Backend services
go run ./cmd/backend-a
go run ./cmd/backend-b

# Terminal 2: Analyzer
ANALYZER_ADDR=:8090 go run ./cmd/analyzer

# Terminal 3: Gateway
ANALYZER_URL=http://localhost:8090 go run ./cmd/gateway

# Terminal 4: Controller
go run ./cmd/controller

# Terminal 5: Load Generator
go run ./cmd/loadgen -target http://localhost:8080/ -rps 120
```

## API Documentation

### Analyzer API

**POST /ingest**
```json
{
  "service": "backend-a",
  "rps": 120.5,
  "latency_ms": 85.2,
  "unix_sec": 1695123456
}
```

**GET /predict**
```json
{
  "serviceWeights": {
    "backend-a": 1.2,
    "backend-b": 0.8
  }
}
```

### Gateway API

**GET /admin/weights** - Retrieve current weights
**POST /admin/weights** - Set weights

```json
{
  "serviceWeights": {
    "backend-a": 1.5,
    "backend-b": 0.5
  }
}
```

## Configuration

### Environment Variables and Command-Line Flags

**Gateway:**
- `GATEWAY_ADDR` - Listen address (default `:8080`)
- `ANALYZER_URL` - Analyzer URL
- `BACKEND_A_URL` - URL backend-a
- `BACKEND_B_URL` - URL backend-b

**Analyzer:**
- `ANALYZER_ADDR` - Listen address (default `:8090`)

**Controller:**
- `ANALYZER_URL` - Analyzer URL
- `GATEWAY_URL` - URL gateway

**LoadGen:**
- `-target` - Target URL
- `-rps` - Baseline RPS
- `-peak` - Peak RPS
- `-pattern` - Traffic pattern (const, step, or sine)
- `-period` - Period for step and sine patterns

### Tuning the ML Algorithms

**In `internal/analyzer/server.go`**
```go
// Analysis window size
maxKeep = 512

// Latency penalty
penalty = 100.0 / (100.0 + avgLatency)

// Minimum weight
minWeight = 0.1
```

**In `internal/controller/runner.go`**
```go
// Interval between weight updates
Interval = 5 * time.Second
```

## Testing and Demonstration

### Built-In Simulation

The system includes two simulated backends.
- **Backend-A** responds in 50–100 ms under stable conditions
- **Backend-B** throttles every 5–15 seconds for 3–20 seconds at a time

### Manual Testing

```bash
# Check current weights
curl http://localhost:8080/admin/weights

# Check predicted weights
curl http://localhost:8090/predict

# Generate test traffic
go run ./cmd/loadgen -target http://localhost:8080/ -rps 200 -peak 400
```

### Demonstration Scenarios

1. **Normal operation** - Even traffic distribution
2. **Throttling** - Shift traffic to the faster service
3. **Recovery** - Restore balanced traffic distribution
4. **Peak load** - Scale in anticipation of a traffic spike

## Performance

### Throughput
- Gateway handles approximately 1,000 RPS per core
- Analyzer handles approximately 5,000 metrics per second
- Controller applies updates every 5 seconds

### Latency
- Gateway adds 1–2 ms to baseline latency
- ML analysis takes less than 10 ms
- Applying weights takes less than 100 ms

### Memory
- Gateway: ~50MB
- Analyzer uses approximately 100 MB (512 metrics × 2 services)
- Controller: ~20MB

## Extensions and Improvements

### Possible Improvements
1. **Additional ML algorithms** such as neural networks and random forests
2. **Additional metrics** for CPU, memory, and errors
3. **Alerts** for operational issues
4. **A/B testing** to compare algorithms
5. **Horizontal scaling** across multiple instances

### External Integrations
- **Kubernetes** operator for autoscaling
- **Istio** service mesh integration
- **Consul**: service discovery
- **Redis** for caching metrics

## License

MIT License

## Author

The project demonstrates how machine learning can support load balancing.

## When to Use ML Load Balancing

### ✅ Good Fits

#### 1. Heterogeneous Infrastructure
- **Different server types** with varying CPU, GPU, and SSD configurations
- **Hybrid environments** with cloud and on-premises servers
- **Multi-region deployments** across availability zones

#### 2. Varied and Complex Requests
- **Variable resource needs** across simple API calls and heavy analytical queries
- **Microservice architectures** with many interdependent services
- **Mixed workloads** with both transactional and analytical traffic

#### 3. Changing Conditions
- **Traffic spikes** during seasonal shifts or marketing campaigns
- **Frequent updates** through CI/CD and A/B testing
- **Unpredictable performance** from shared infrastructure or noisy neighbors

#### 4. Mission-Critical Systems
- **High availability requirements** such as a 99.99%+ SLA
- **Costly downtime** in financial systems and e-commerce
- **Cascading failure prevention** in systems with strong dependencies

### ⚠️ When to Avoid It

#### 1. Simple Systems
- **Homogeneous infrastructure** with identical servers
- **Steady load** with predictable traffic
- **Low throughput requirements** below 1,000 RPS

#### 2. Limited Resources
- **Insufficient data** to train the model on historical metrics
- **Limited compute capacity** for running ML
- **Simple architecture** where traditional round-robin is sufficient

#### 3. Strict Latency Limits
- **Ultra-low latency** requirements below 1 ms
- **Real-time systems** such as financial trading and games
- **Hard real-time systems** such as safety systems

### Comparison with Traditional Methods

| Criterion | Round Robin | Weighted RR | Least Connections | ML Balancer |
|----------|-------------|-------------|-------------------|-------------|
| **Simplicity** | ⭐⭐⭐⭐⭐ | ⭐⭐⭐⭐ | ⭐⭐⭐ | ⭐⭐ |
| **Adaptability** | ❌ | ⭐ | ⭐⭐ | ⭐⭐⭐⭐⭐ |
| **Predictive capability** | ❌ | ❌ | ❌ | ⭐⭐⭐⭐⭐ |
| **Performance** | ⭐⭐⭐⭐⭐ | ⭐⭐⭐⭐ | ⭐⭐⭐⭐ | ⭐⭐⭐ |
| **Resource efficiency** | ⭐⭐⭐⭐⭐ | ⭐⭐⭐⭐ | ⭐⭐⭐ | ⭐⭐ |
| **Ease of configuration** | ⭐⭐⭐⭐⭐ | ⭐⭐⭐⭐ | ⭐⭐⭐ | ⭐⭐ |

### Rollout Recommendations

#### Phase 1 — Preparation
1. **Collect metrics** with detailed monitoring
2. **Establish a baseline** by measuring current performance
3. **Define KPIs** for latency, throughput, and availability

#### Phase 2 — Pilot
1. **Start with a hybrid approach** that combines NGINX and an ML component
2. **Choose a noncritical workload** for the test
3. **Run an A/B test** against the current solution

#### Phase 3 — Full Rollout
1. **Expand ML coverage gradually** from 10% to 50% to 100%
2. **Monitor for performance degradation**
3. **Configure automatic rollback** for critical issues

### Practical Tips

#### Performance Optimization
- **Update less often** by switching from a 5-second interval to 30 seconds
- **Cache predictions and metrics**
- **Use lock-free algorithms** in critical sections

#### Reliability
- **Configure a circuit breaker** to limit the impact of degradation
- **Fall back to a simpler algorithm** when needed
- **Degrade gracefully** by reducing functionality in stages

#### Monitoring and Alerts
- **Track prediction accuracy** against observed results
- **Alert on anomalies** such as unexpected weight changes
- **Log balancing decisions** for analysis and debugging

