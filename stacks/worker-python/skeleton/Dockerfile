FROM python:{{params.python_version}}-slim AS builder
WORKDIR /app

# Dépendances système minimales
RUN apt-get update && apt-get install -y --no-install-recommends \
    build-essential && rm -rf /var/lib/apt/lists/*

COPY requirements.txt .
RUN pip install --no-cache-dir --user -r requirements.txt

FROM python:{{params.python_version}}-slim
WORKDIR /app

# Utilisateur non root ; dépendances installées copiées dans son dossier
RUN useradd --create-home --uid 10001 app
COPY --from=builder --chown=app:app /root/.local /home/app/.local
COPY --chown=app:app . .

ENV PYTHONUSERBASE=/home/app/.local
ENV PATH=/home/app/.local/bin:$PATH
ENV PYTHONUNBUFFERED=1
ENV PYTHONDONTWRITEBYTECODE=1

EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 \
    CMD python -c "import urllib.request; urllib.request.urlopen('http://localhost:8080/healthz')"

USER app
CMD ["uvicorn", "main:app", "--host", "0.0.0.0", "--port", "8080"]

