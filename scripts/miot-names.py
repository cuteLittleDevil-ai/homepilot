"""Refresh the public Chinese product name index without replacing a good cache on failure."""
import json
import re
import subprocess
import time
from pathlib import Path
from urllib.parse import quote


def collect(fetch):
    products = {}
    for keyword in ("小米", "米家"):
        for page in range(1, 101):
            url = "https://home.miot-spec.com/s/" + quote(keyword)
            if page > 1:
                url += f"?page={page}"
            block = re.search(r'<script data-page="app" type="application/json">(.*?)</script>', fetch(url), re.S)
            if not block:
                raise ValueError("missing product catalog")
            result = json.loads(block.group(1))["props"]["results"]
            if result["current_page"] != page or not result["data"]:
                raise ValueError("incomplete product catalog")
            for row in result["data"]:
                model = row["model"]
                if re.fullmatch(r'[a-zA-Z0-9_-]+(?:\.[a-zA-Z0-9_-]+){2,}', model) and row["name"]:
                    products[model] = {"name": row["name"], "description": row.get("desc") or ""}
            if not result["next_page_url"]:
                break
        else:
            raise ValueError("product catalog truncated")
    if not products:
        raise ValueError("empty product catalog")
    return products


def download(url):
    time.sleep(1)
    return subprocess.check_output(["curl", "-fsS", "--max-time", "20", "--retry", "2", url]).decode()


def save(products):
    path = Path(".collector/community/miot-names.json")
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_suffix(".json.tmp")
    tmp.write_text(json.dumps(products, ensure_ascii=False, sort_keys=True), encoding="utf-8")
    tmp.replace(path)
    print(f"MIoT product names: {len(products)}")


if __name__ == "__main__":
    save(collect(download))
