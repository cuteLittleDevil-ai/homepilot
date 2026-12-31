FROM python:3.11-slim-bookworm
WORKDIR /app
ENV HF_HUB_OFFLINE=1 TOKENIZERS_PARALLELISM=false PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
COPY requirements.txt .
RUN if [ "$(uname -m)" = x86_64 ]; then \
      pip install --no-cache-dir --index-url https://download.pytorch.org/whl/cpu torch==2.7.0+cpu; \
    fi && pip install --no-cache-dir -r requirements.txt
COPY compare.py vector_index.py service.py ./
USER 1000:1000
EXPOSE 8000
CMD ["uvicorn", "service:app", "--host", "0.0.0.0", "--port", "8000", "--workers", "1", "--no-access-log"]
