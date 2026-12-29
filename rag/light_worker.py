"""One isolated LightRAG build. Only structured progress goes to the admin."""
import asyncio
import json
import logging
import shutil
import sys
import tempfile
from time import monotonic
from pathlib import Path

import httpx
import numpy as np
from lightrag import LightRAG, QueryParam
from lightrag.constants import GRAPH_FIELD_SEP
from lightrag.utils import EmbeddingFunc, Tokenizer
from openai import AsyncOpenAI

from compare import MODEL
from light_delta import ROOT, SIZE, OVERLAP, content, plan

LLM = "deepseek-flash"


class Characters:
    # Bound Chinese text by code points without fetching a remote tokenizer.
    def encode(self, text):
        return list(map(ord, text))

    def decode(self, tokens):
        return "".join(map(chr, tokens))


def graph_store(directory, llm, embed):
    return LightRAG(
        working_dir=str(directory), tokenizer=Tokenizer("characters", Characters()),
        chunk_token_size=SIZE, chunk_overlap_token_size=OVERLAP,
        llm_model_func=llm, llm_model_name=LLM, llm_model_max_async=2,
        entity_extract_max_gleaning=0, addon_params={"language": "Chinese"},
        embedding_func=EmbeddingFunc(embedding_dim=512, max_token_size=512,
                                     func=embed, model_name=MODEL),
        embedding_batch_num=16,
    )


async def search(directory, question, limit, encode):
    async def offline(*args, **kwargs):
        raise RuntimeError("LLM disabled for comparison")

    async def embed(texts, **kwargs):
        return np.asarray(await encode(texts), dtype=np.float32)

    rag = graph_store(directory, offline, embed)
    await rag.initialize_storages()
    try:
        # Supplying both keyword lists bypasses model-based keyword extraction.
        result = await rag.aquery_data(question, QueryParam(
            mode="hybrid", hl_keywords=[question], ll_keywords=[question],
            top_k=limit, chunk_top_k=limit * 4, enable_rerank=False))
        if result["status"] != "success":
            if result.get("metadata", {}).get("failure_reason") == "no_results":
                return []
            raise RuntimeError("LightRAG retrieval failed")
        data = result["data"]
        rows = {}
        for chunk in data["chunks"]:
            key = chunk["file_path"]
            if key in rows:
                continue
            # Only attach edges supported by this exact evidence chunk.
            edges = [dict(source=r["src_id"], target=r["tgt_id"], keywords=r["keywords"])
                     for r in data["relationships"]
                     if chunk["chunk_id"] and chunk["chunk_id"] in r["source_id"].split(GRAPH_FIELD_SEP)]
            rows[key] = dict(id=key, text=chunk["content"], edges=edges)
            if len(rows) == limit:
                break
        return list(rows.values())
    finally:
        await rag.finalize_storages()


async def build(products, directory, complete, encode, report, trial=False, changes=None):
    details = []
    done = calls = reused = vectors = 0

    def step(phase, **extra):
        if details:
            if done < len(details):
                details[-1]["ms"] = round((monotonic() - started) * 1000)
            extra["details"] = [row.copy() for row in details]
        report(dict(phase=phase, done=done, calls=calls, reused=reused, vectors=vectors, **extra))

    async def llm(prompt, system_prompt=None, history_messages=None, **kwargs):
        nonlocal calls
        messages = [{"role": "system", "content": system_prompt}] if system_prompt else []
        messages.extend(history_messages or [])
        messages.append({"role": "user", "content": prompt})
        calls += 1
        # LightRAG 1.5.8 supplies a system prompt for extraction only.
        kind = "extract" if system_prompt else "summary"
        if trial:
            details[-1][kind] += 1
        step(kind)
        answer = await complete(messages)
        if not answer or not answer.strip():
            raise ValueError("empty completion")
        return answer

    async def embed(texts, **kwargs):
        nonlocal vectors
        step("embed")
        batch = np.asarray(await encode(texts), dtype=np.float32)
        if batch.shape != (len(texts), 512) or not np.isfinite(batch).all():
            raise ValueError("invalid embedding")
        vectors += len(batch)
        return batch

    step("prepare")
    await embed(["智能开关"])
    vectors = 0  # Exclude the health check.
    step("prepare")
    rag = graph_store(directory, llm, embed)
    await rag.initialize_storages()
    try:
        changed = set()
        if changes is not None:
            for item in changes:
                changed.add(item["id"])
                if item["kind"] != "新增":
                    step("remove")
                    result = await rag.adelete_by_doc_id(item["id"])
                    if result.status != "success":
                        raise RuntimeError("document removal failed")
        for product in products:
            if trial:
                started = monotonic()
                label = " · ".join(filter(None, [product["name"], product.get("sku") or product.get("model")]))
                details.append(dict(name=label, chunks=0, extract=0, summary=0, ms=0, reused=False))
            doc_id = product["id"]
            status = await rag.doc_status.get_by_id(doc_id)
            was_processed = bool(status and status["status"] == "processed")
            if changes is not None and was_processed != (doc_id not in changed):
                raise RuntimeError("unexpected document state")
            if not was_processed:
                step("insert")
                await rag.ainsert(content(product), ids=[doc_id], file_paths=[doc_id])
                status = await rag.doc_status.get_by_id(doc_id)
                if not status or status["status"] != "processed":
                    raise RuntimeError("document failed")
            else:
                reused += 1
            if trial:
                details[-1].update(chunks=status["chunks_count"], reused=was_processed,
                                   ms=round((monotonic() - started) * 1000))
            done += 1
            step("save")
        graph = rag.chunk_entity_relation_graph
        entities = await graph.get_all_nodes()
        relations = await graph.get_all_edges()
        nodes, edges = len(entities), len(relations)
        if not nodes:
            raise RuntimeError("empty graph")
    finally:
        await rag.finalize_storages()
    if changes is not None:
        docs = json.loads((directory / "kv_store_doc_status.json").read_text())
        fragments = json.loads((directory / "kv_store_text_chunks.json").read_text())
        if docs.keys() != {p["id"] for p in products} or any(
                part["full_doc_id"] not in docs or part["file_path"] != part["full_doc_id"]
                for part in fragments.values()):
            raise RuntimeError("stale document")
        if any(key not in fragments for row in entities + relations
               for key in row["source_id"].split(GRAPH_FIELD_SEP) if key):
            raise RuntimeError("stale graph evidence")
    step("complete", nodes=nodes, edges=edges)


async def incremental(request, complete, encode, report, root=ROOT):
    products, versions = request["products"], request["versions"]
    preview = plan(products, versions, root)
    if preview.get("base") != request["base"] or preview.get("snapshot") != request["snapshot"]:
        raise ValueError("snapshot changed")
    # Never point the SDK at the original graph for a write. Publish by rename
    # only after all graph, vector and evidence files have been finalized.
    with tempfile.TemporaryDirectory(dir=root, prefix=".increment-") as staging:
        directory = Path(staging) / "graph"
        shutil.copytree(root / preview["base"], directory)
        await build(products, directory, complete, encode, report, changes=preview["changes"])
        (directory / "versions.json").write_text(json.dumps(versions))
        directory.rename(root / preview["snapshot"])


async def main():
    logging.disable(logging.CRITICAL)
    request = json.load(sys.stdin)
    trial = request.get("trial", False)
    if trial and (len(request["products"]) != 10 or len({p["id"] for p in request["products"]}) != 10):
        raise ValueError("expected ten unique products")
    directory = Path(".rag/light-trials" if trial else ".rag/light") / request["snapshot"]
    async with httpx.AsyncClient(trust_env=False, timeout=90) as local:
        async def encode(texts):
            res = await local.post("http://127.0.0.1:8000/embed", json={"texts": texts},
                                   headers={"X-HomePilot": "admin"})
            return res.raise_for_status().json()["vectors"]

        if "query" in request:
            rows = await search(directory, request["query"], request["topK"], encode)
            print(json.dumps(rows))
            return

        key = Path(".secrets/deepseek_api_key").read_text().strip()
        if not key:
            raise ValueError("missing key")
        async with AsyncOpenAI(
            api_key=key, base_url="https://api.deepseek.com", max_retries=0,
            http_client=httpx.AsyncClient(trust_env=False, timeout=120),
        ) as cloud:
            async def complete(messages):
                result = await cloud.chat.completions.create(
                    model=LLM, messages=messages, extra_body={"thinking": {"type": "disabled"}})
                choice = result.choices[0]
                if choice.finish_reason != "stop":
                    raise ValueError("incomplete response")
                return choice.message.content

            def report(event):
                print("progress " + json.dumps(event), flush=True)

            if request.get("base"):
                await incremental(request, complete, encode, report)
                return
            await build(request["products"], directory, complete, encode, report, trial=trial)


        # Only fully persisted builds are eligible for comparison.
        manifest = directory / "versions.tmp"
        manifest.write_text(json.dumps(request["versions"]))
        manifest.replace(directory / "versions.json")


if __name__ == "__main__":
    asyncio.run(main())
