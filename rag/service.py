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
        self.index = vector_index.HybridIndex(self.db, self.revision, self.encode)
        mark("connect")
        self.status = dict(model=compare.MODEL, startupMs=round((last-START)*1000, 2),
                           stages=stages, bgeDeltaMB=round((after-before)/1e6, 2),
                           weightsMB=round(weights/1e6, 2), rssMB=round(rss_bytes()/1e6, 2))
        logger.info("BGE ready: model=%s load_and_warmup_rss_delta=%.2f MB weights=%.2f MB process_rss=%.2f MB",
                    compare.MODEL, self.status["bgeDeltaMB"], self.status["weightsMB"], self.status["rssMB"])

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


class Detail(BaseModel):
    text: str = Field(min_length=1)
    url: str = Field(pattern=r"^https://")
    position: int = Field(default=0, ge=0)
    imageHash: str | None = Field(default=None, pattern=r"^[a-f0-9]{64}$")


class Product(BaseModel):
    id: str
    name: str
    sku: str | None
    model: str | None
    url: str
    members: list[Member]
    published: bool = False
    family: str = ""
    shopDigest: str | None = Field(default=None, pattern=r"^[a-f0-9]{64}$")
    details: list[Detail] = Field(default_factory=list)

    @field_validator("details")
    @classmethod
    def check_sources(cls, pages, info):
        if pages and (not info.data.get("family") or not info.data.get("shopDigest")):
            raise ValueError("missing family source")
        if any(bool(p.position) != bool(p.imageHash) for p in pages):
            raise ValueError("incomplete image source")
        return pages


class Build(BaseModel):
    release: int = Field(default=0, ge=0, strict=True)
    products: list[Product] = Field(min_length=1)
    versions: dict[str, str]


class Sync(BaseModel):
    batches: list[str] = Field(min_length=1, max_length=100)
    products: list[Product]
    versions: dict[str, str]


class Search(BaseModel, extra="forbid"):
    release: int = Field(default=0, ge=0, strict=True)
    query: str = Field(min_length=1, max_length=200)
    topK: int = Field(ge=1, le=10)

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


def selected_index(runtime, release):
    if not release:
        return runtime.index
    return vector_index.HybridIndex(runtime.db, runtime.revision, runtime.encode, release)


def retrieve(body: Search | Build | Sync):
    if not slot.acquire(blocking=False):
        raise HTTPException(429, "search in progress")
    try:
        runtime = app.state.runtime
        if isinstance(body, Sync):
            result = runtime.index.sync(body.batches, [p.model_dump(exclude_unset=True) for p in body.products], body.versions)
            result["versions"] = runtime.index.active["versions"]
            result["stages"] = []
        elif isinstance(body, Build):
            result = selected_index(runtime, body.release).build([p.model_dump(exclude_unset=True) for p in body.products], body.versions)
            result["stages"] = []
        else:
            result = selected_index(runtime, body.release).search(body.query, body.topK)
        if isinstance(body, (Build, Search)) and body.release:
            result["release"] = body.release
        result["startup"] = runtime.status
        return result
    except vector_index.IndexUnavailable:
        raise HTTPException(409, "build index first") from None
    except Exception as exc:
        logger.error("Search failed: %s", type(exc).__name__)
        raise HTTPException(503, "retrieval failed") from None
    finally:
        slot.release()


@app.post("/index")
def build(body: Build):
    return retrieve(body)


@app.post("/search")
def search(body: Search):
    return retrieve(body)


@app.post("/sync")
def sync(body: Sync):
    return retrieve(body)


@app.get("/index")
def index_status(release: int = 0):
    if release < 0:
        raise HTTPException(400, "invalid release")
    active = selected_index(app.state.runtime, release).active
    return {**({"release": release} if release else {}), "index": active["stats"] if active else None, "busy": slot.locked()}
