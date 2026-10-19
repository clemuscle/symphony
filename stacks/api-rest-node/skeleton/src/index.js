/**
 * {{SERVICE_NAME}} — API REST Node.js
 */
const express = require("express");
const client = require("prom-client");
const winston = require("winston");

const SERVICE_NAME = "{{SERVICE_NAME}}";
const VERSION = process.env.VERSION || "dev";
const PORT = process.env.PORT || 8080;

// Logger structuré JSON
const logger = winston.createLogger({
  level: process.env.LOG_LEVEL || "{{params.log_level}}",
  format: winston.format.combine(
    winston.format.timestamp(),
    winston.format.json()
  ),
  transports: [new winston.transports.Console()],
});

const app = express();
app.use(express.json());

// Métriques Prometheus : requêtes par méthode et code de réponse, et durée
// des requêtes ; Symphony en tire le taux d'erreurs, la latence p99 et les
// SLO. /healthz et /metrics ne sont pas comptées.
const registry = new client.Registry();
const requests = new client.Counter({
  name: "http_requests_total",
  help: "Total HTTP requests",
  labelNames: ["method", "code"],
  registers: [registry],
});
const duration = new client.Histogram({
  name: "http_request_duration_seconds",
  help: "HTTP request duration",
  registers: [registry],
});
app.use((req, res, next) => {
  if (req.path === "/healthz" || req.path === "/metrics") return next();
  const end = duration.startTimer();
  res.on("finish", () => {
    end();
    requests.inc({ method: req.method, code: String(res.statusCode) });
  });
  next();
});

// Logging middleware
app.use((req, res, next) => {
  logger.info({ method: req.method, path: req.path, ip: req.ip });
  next();
});

// Healthcheck
app.get("/healthz", (req, res) => {
  res.json({ status: "ok", service: SERVICE_NAME, version: VERSION });
});

// Métriques Prometheus
app.get("/metrics", async (req, res) => {
  res.set("Content-Type", registry.contentType);
  res.send(await registry.metrics());
});

// Route principale
app.get("/", (req, res) => {
  res.json({ service: SERVICE_NAME, status: "running", version: VERSION });
});

// Graceful shutdown
process.on("SIGTERM", () => {
  logger.info("SIGTERM received, shutting down gracefully");
  process.exit(0);
});

if (require.main === module) {
  app.listen(PORT, () => {
    logger.info({ msg: `${SERVICE_NAME} started`, port: PORT, version: VERSION });
  });
}

module.exports = app;

