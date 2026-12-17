"""Tests pour {{SERVICE_NAME}}"""
import pytest
from fastapi.testclient import TestClient

from main import app

client = TestClient(app)


def test_healthcheck():
    """Le healthcheck doit retourner 200 avec status ok"""
    response = client.get("/healthz")
    assert response.status_code == 200
    data = response.json()
    assert data["status"] == "ok"
    assert "service" in data
    assert "version" in data


def test_root():
    """La route racine doit retourner le nom du service"""
    response = client.get("/")
    assert response.status_code == 200
    data = response.json()
    assert data["status"] == "running"


def test_metrics():
    """Les requêtes sont comptées par code (pas /healthz), avec leur durée"""
    client.get("/")
    client.get("/healthz")
    response = client.get("/metrics")
    assert response.status_code == 200
    assert 'http_requests_total{code="200",method="GET"}' in response.text
    assert "http_request_duration_seconds_bucket" in response.text



def test_database_absent():
    """Sans base (paramètre postgres), /db répond 404"""
    response = client.get("/db")
    assert response.status_code == 404
    assert response.json()["database"] == "aucune"
