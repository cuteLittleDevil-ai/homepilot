"""Local retrieval only. Both rankings use the same ordered evidence chunks."""
from collections import Counter
from hashlib import sha256
import json
import math
import re
from time import perf_counter

MODEL = "bge-small-zh-v1.5"
# Search aliases only, never evidence of automation or pairing support.
ALIASES = {
    "occupancy-status": "人体存在状态",
    "motion-detected": "检测到人体移动",
    "no-motion-duration": "无移动持续时间",
    "no-one-duration": "无人持续时间",
    "illumination": "光照强度",
    "electric-power": "实时功率",
    "power-consumption": "用电量",
    "double-click": "双击",
    "long-press": "长按",
}


def requested_capabilities(query):
    words = set(terms(query))
    return [code for code, alias in ALIASES.items() if alias in query or code in words]


def detail_chunks(product, base):
    # Series copy is retrieval context only. Keep it separate from device declarations.
    seen = set()
    for page in product.get("details", []):
        text = page["text"].strip()
        if not text or text in seen:
            continue
        seen.add(text)
        source = {k: v for k, v in page.items() if k != "text"}
        source["shopDigest"] = product["shopDigest"]
        source["family"] = product["family"]
        # Keep long OCR images searchable beyond the encoder's 512-token window.
        for start in range(0, len(text), 280):
            fragment = text[start:start+320]
            yield dict(base, sku=product.get("sku"), text=f'{product["family"]} · {fragment}',
                       detail=dict(source, offset=start))
            if start + 320 >= len(text):
                break


def chunks(products):
    for product in products:
        title = " ".join(filter(None, (product["name"], product["sku"], product["model"])))
        base = dict(id=product["id"], name=product["name"], url=product["url"])
        if product.get("published"):
            base["published"] = True
        yield dict(base, text=title)
        yield from detail_chunks(product, base)
        for m in product["members"]:
            code = m["code"]
            alias = ALIASES.get(code, "")
            text = f'{title} · {m["service"]} / {m["kind"]} / {code} {alias}'
            yield dict(base, text=text.strip(), member=m, alias=alias)


def terms(text):
    for word in re.findall(r"[a-z0-9]+(?:[._-][a-z0-9]+)*|[一-鿿]+", text.lower()):
        if len(word) > 1 and "一" <= word[0] <= "鿿":
            yield from (word[i:i+2] for i in range(len(word)-1))
        else:
            yield word


def bm25(query, docs):
    counts = [Counter(terms(doc["text"])) for doc in docs]
    lengths = [sum(c.values()) for c in counts]
    avg = sum(lengths) / len(counts) or 1
    freq = Counter(term for c in counts for term in c)
    weights = {t: math.log1p((len(docs)-freq[t]+0.5)/(freq[t]+0.5))
               for t in sorted(set(terms(query))) if freq[t]}
    return [sum(w * c[t] * 2.2 / (c[t] + 1.2 * (0.25 + 0.75 * size / avg))
                for t, w in weights.items() if c[t])
            for c, size in zip(counts, lengths)]


def rank(docs, scores, positive=False):
    # Compare products, so a model with 30 declarations cannot take all top slots.
    best = {}
    for i in sorted(range(len(docs)), key=lambda i: -scores[i]):
        if not positive or scores[i] > 0:
            best.setdefault(docs[i]["id"], i)
    return {key: (r, i) for r, (key, i) in enumerate(best.items(), 1)}


def compare(request, cosine):
    stages = []
    last = perf_counter()

    def mark(name):
        nonlocal last
        now = perf_counter()
        stages.append(dict(name=name, ms=(now - last) * 1000))
        last = now
        return now

    query, products, k = request["query"], request["products"], request["topK"]
    docs = list(chunks(products))
    if not docs or not query.strip() or not 1 <= k <= 10:
        raise ValueError("invalid dataset, query or topK")
    snapshot = sha256(json.dumps(docs, sort_keys=True).encode()).hexdigest()
    start = mark("documents")
    dense, encoded = cosine(query, docs, mark)
    vector = rank(docs, dense)
    middle = mark("rank")
    sparse = bm25(query, docs)
    lexical = rank(docs, sparse, positive=True)
    mark("bm25")
    rows = []
    for key, (vr, i) in vector.items():
        br, j = lexical.get(key, (None, None))
        rows.append(dict(doc=docs[i], vectorRank=vr, similarity=dense[i],
                         bmRank=br, bmScore=sparse[j] if br else None,
                         bmDoc=docs[j] if br and i != j else None,
                         rrf=1/(60+vr) + (1/(60+br) if br else 0)))
    hybrid = sorted(rows, key=lambda row: -row["rrf"])
    end = mark("rrf")
    return dict(stages=stages, snapshot=snapshot, model=MODEL, count=len(products), chunks=len(docs),
                vectors=len({d["text"] for d in docs}), encoded=encoded,
                vector=rows[:k], hybrid=hybrid[:k], vectorMs=round(1000*(middle-start)),
                extraMs=round(1000*(end-middle), 2))
