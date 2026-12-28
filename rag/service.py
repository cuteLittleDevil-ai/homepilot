"""One CPU worker per model. Serve the Go admin via the local Compose port."""
from time import perf_counter

START = perf_counter()

from contextlib import asynccontextmanager
import logging
import os
from pathlib import Path
from threading import Lock

from fastapi import FastAPI, HTTPException, Request
from fastapi.responses import JSONResponse
from pydantic import BaseModel, Field, field_validator
from qdrant_client import QdrantClient

import compare
import vector_index

logger = logging.getLogger("uvicorn.error")


def rss_bytes():
    # Linux /proc reports resident pages, not the historical maximum RSS.
    return int(Path("/proc/self/statm").read_text().split()[1]) * os.sysconf("SC_PAGE_SIZE")


class Runtime:
    def __init__(self):
        stages = []
        last = START

        def mark(name):
            nonlocal last
            now = perf_counter()
            stages.append(dict(name=name, ms=round(1000 * (now-last), 2)))
            last = now

        mark("imports")
        import torch
        torch.set_num_threads(4)
        mark("torch")
        from transformers import AutoModel, AutoTokenizer
        mark("transformers")

        path = Path(".models") / compare.MODEL
        self.revision = vector_index.fingerprint(path)
        mark("fingerprint")
        before = rss_bytes()
        tokenizer = AutoTokenizer.from_pretrained(path, local_files_only=True)
        mark("tokenizer")
        model = AutoModel.from_pretrained(path, local_files_only=True, use_safetensors=True).eval()
        mark("model")

        @torch.inference_mode()
        def encode(texts):
            inputs = tokenizer(texts, padding=True, truncation=True,
                               max_length=512, return_tensors="pt")
            cls = model(**inputs).last_hidden_state[:, 0]
            return torch.nn.functional.normalize(cls).tolist()

        self.encode = encode
        self.encode(["智能开关"])
        mark("warmup")
        after = rss_bytes()
        weights = sum(p.numel() * p.element_size() for p in model.parameters())
        self.db = QdrantClient(url="http://qdrant:6333", timeout=10, trust_env=False)
        self.db.get_collections()
        mark("connect")
        self.status = dict(model=compare.MODEL, startupMs=round((last-START)*1000, 2),
                           stages=stages, bgeDeltaMB=round((after-before)/1e6, 2),
                           weightsMB=round(weights/1e6, 2), rssMB=round(rss_bytes()/1e6, 2))
        logger.info("BGE ready: model=%s load_and_warmup_rss_delta=%.2f MB weights=%.2f MB process_rss=%.2f MB",
                    compare.MODEL, self.status["bgeDeltaMB"], self.status["weightsMB"], self.status["rssMB"])

    def cosine(self, query, docs, mark):
        return vector_index.search(self.db, self.revision, [d["text"] for d in docs],
                                   "为这个句子生成表示以用于检索相关文章：" + query, self.encode, mark)


@asynccontextmanager
async def lifespan(app):
    runtime = Runtime()
    app.state.runtime = runtime
    try:
        yield
    finally:
        runtime.db.close()


app = FastAPI(lifespan=lifespan, docs_url=None, redoc_url=None, openapi_url=None)
slot = Lock()


@app.middleware("http")
async def internal_only(request: Request, call_next):
    # Only the Go service should submit a snapshot for index synchronisation.
    if request.method == "POST" and (request.headers.get("origin") or
                                     request.headers.get("x-homepilot") != "admin"):
        return JSONResponse({"detail": "internal request required"}, status_code=403)
    return await call_next(request)


class Member(BaseModel):
    key: str
    code: str
    service: str
    kind: str
    url: str


class Product(BaseModel):
    id: str
    name: str
    sku: str | None
    model: str | None
    url: str
    members: list[Member]


class Search(BaseModel):
    query: str = Field(min_length=1, max_length=200)
    topK: int = Field(ge=1, le=10)
    products: list[Product] = Field(min_length=1)

    @field_validator("query")
    @classmethod
    def nonempty(cls, value):
        if not value.strip():
            raise ValueError("empty query")
        return value.strip()


class Embed(BaseModel):
    texts: list[str] = Field(min_length=1, max_length=32)


@app.get("/health")
def health():
    return {"ready": True}


@app.get("/status")
def status():
    return app.state.runtime.status


@app.post("/embed")
def embed(body: Embed):
    if any(not text.strip() or len(text) > 4096 for text in body.texts):
        raise HTTPException(422, "invalid text")
    return {"vectors": app.state.runtime.encode(body.texts)}


@app.post("/search")
def search(body: Search):
    if not slot.acquire(blocking=False):
        raise HTTPException(429, "search in progress")
    try:
        runtime = app.state.runtime
        result = compare.compare(body.model_dump(), runtime.cosine)
        result["startup"] = runtime.status
        return result
    except Exception as exc:
        logger.error("Search failed: %s", type(exc).__name__)
        raise HTTPException(503, "retrieval failed") from None
    finally:
        slot.release()
