"""{{SERVICE_NAME}} — API REST Python avec FastAPI"""
import logging
import os
import time
from contextlib import asynccontextmanager

from fastapi import FastAPI, Request
from fastapi.responses import JSONResponse, Response
from prometheus_client import CONTENT_TYPE_LATEST, Counter, Histogram, generate_latest
from pydantic import BaseModel

# Logger structuré ; LOG_LEVEL : debug, info, warning ou error
logging.basicConfig(
    level=os.getenv("LOG_LEVEL", "{{params.log_level}}").upper(),
    format='{"time": "%(asctime)s", "level": "%(levelname)s", "msg": "%(message)s"}',
)
logger = logging.getLogger(__name__)

SERVICE_NAME = "{{SERVICE_NAME}}"
VERSION = os.getenv("VERSION", "dev")
# Base PostgreSQL de l'infra de la stack, si elle en a une
DATABASE_URL = os.getenv("DATABASE_URL", "")


@asynccontextmanager
async def lifespan(app: FastAPI):
    logger.info(f"Starting {SERVICE_NAME} v{VERSION}")
    yield
    logger.info(f"Shutting down {SERVICE_NAME}")


app = FastAPI(
    title=SERVICE_NAME,
    version=VERSION,
    lifespan=lifespan,
)


# Métriques Prometheus : requêtes par méthode et code de réponse, et durée des
# requêtes ; Symphony en tire le taux d'erreurs, la latence p99 et les SLO.
# /healthz et /metrics ne sont pas comptées.
REQUESTS = Counter("http_requests", "Total HTTP requests", ["method", "code"])
DURATION = Histogram("http_request_duration_seconds", "HTTP request duration")
NOT_COUNTED = {"/healthz", "/metrics"}


@app.middleware("http")
async def count_requests(request: Request, call_next):
    if request.url.path in NOT_COUNTED:
        return await call_next(request)
    start = time.perf_counter()
    code = 500
    try:
        response = await call_next(request)
        code = response.status_code
        return response
    finally:
        DURATION.observe(time.perf_counter() - start)
        REQUESTS.labels(method=request.method, code=str(code)).inc()


class HealthResponse(BaseModel):
    status: str
    service: str
    version: str


@app.get("/healthz", response_model=HealthResponse)
async def healthcheck():
    return HealthResponse(status="ok", service=SERVICE_NAME, version=VERSION)


@app.get("/metrics")
async def metrics():
    """Endpoint Prometheus"""
    return Response(generate_latest(), media_type=CONTENT_TYPE_LATEST)


@app.get("/")
async def root():
    logger.info("root endpoint called")
    return {"service": SERVICE_NAME, "status": "running", "version": VERSION}



@app.get("/db")
def database():
    """Base PostgreSQL : la version du serveur, ou 404 sans base"""
    if not DATABASE_URL:
        return JSONResponse({"database": "aucune"}, status_code=404)
    import psycopg

    with psycopg.connect(DATABASE_URL, connect_timeout=3) as conn:
        version = conn.execute("select version()").fetchone()[0]
    return {"database": "postgres", "version": version}
