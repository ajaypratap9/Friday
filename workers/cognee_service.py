#!/usr/bin/env python3
"""
FRIDAY Cognee Knowledge-Graph Memory Sidecar (https://github.com/topoteretes/cognee).
Runs loopback-only (127.0.0.1:8765) on the VPS or desktop host using Google Gemini
(`LLM_PROVIDER=gemini`, `EMBEDDING_PROVIDER=gemini`) and persistent local SQLite + LanceDB storage.
Maintains strict per-user datasets (`user_ajay`, `user_team_devkumar`, `user_team_akshaypratap`)
plus an Admin cross-team graph (`friday_admin_all`).
"""

import asyncio
import os
from contextlib import asynccontextmanager
from pathlib import Path


def _load_dotenv(env_path: Path):
    if not env_path.is_file():
        return
    for raw in env_path.read_text(encoding="utf-8", errors="ignore").splitlines():
        line = raw.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        k, v = line.split("=", 1)
        k = k.strip()
        v = v.strip().strip('"').strip("'")
        if k and k not in os.environ:
            os.environ[k] = v


_repo_root = Path(__file__).resolve().parents[1]
for cand in (Path("/etc/friday/.env"), _repo_root / ".env"):
    _load_dotenv(cand)

_gemini_key = (
    os.environ.get("COGNEE_API_KEY")
    or os.environ.get("GEMINI_CHAT_KEY")
    or os.environ.get("GEMINI_PLAN_KEY")
    or os.environ.get("GEMINI_LIVE_KEY")
    or ""
).strip()

_data_dir = Path(os.environ.get("FRIDAY_COGNEE_DATA_DIR", "/var/lib/friday/cognee"))
if not _data_dir.parent.exists():
    _data_dir = Path.home() / ".local" / "share" / "friday" / "cognee"
_data_dir.mkdir(parents=True, exist_ok=True)
(_data_dir / "system").mkdir(parents=True, exist_ok=True)
(_data_dir / "data").mkdir(parents=True, exist_ok=True)

# Configure Cognee BEFORE importing cognee package
os.environ.setdefault("LLM_PROVIDER", "gemini")
os.environ.setdefault("LLM_MODEL", os.environ.get("COGNEE_LLM_MODEL", "gemini/gemini-flash-lite-latest"))
if _gemini_key:
    os.environ.setdefault("LLM_API_KEY", _gemini_key)
    os.environ.setdefault("EMBEDDING_API_KEY", _gemini_key)
os.environ.setdefault("EMBEDDING_PROVIDER", "gemini")
os.environ.setdefault("EMBEDDING_MODEL", os.environ.get("COGNEE_EMBEDDING_MODEL", "gemini/gemini-embedding-001"))
os.environ.setdefault("DB_PROVIDER", "sqlite")
os.environ.setdefault("DB_NAME", "cognee_db")
os.environ.setdefault("VECTOR_DB_PROVIDER", "lancedb")
os.environ.setdefault("SYSTEM_ROOT_DIRECTORY", str(_data_dir / "system"))
os.environ.setdefault("DATA_ROOT_DIRECTORY", str(_data_dir / "data"))
os.environ.setdefault("ENABLE_BACKEND_ACCESS_CONTROL", "false")

import cognee  # noqa: E402
from cognee import SearchType  # noqa: E402
from fastapi import FastAPI  # noqa: E402
from pydantic import BaseModel  # noqa: E402
import uvicorn  # noqa: E402


class IngestRequest(BaseModel):
    dataset: str
    mirror_dataset: str = ""
    text: str


class SearchRequest(BaseModel):
    datasets: list[str]
    query: str
    limit: int = 6


ingest_queue: asyncio.Queue[IngestRequest] = asyncio.Queue(maxsize=256)
_worker_task: asyncio.Task | None = None


async def _ingest_worker():
    while True:
        item = await ingest_queue.get()
        try:
            text = item.text.strip()
            ds = item.dataset.strip()
            if text and ds:
                await cognee.add([text], dataset_name=ds)
                await cognee.cognify(datasets=[ds])
            mds = item.mirror_dataset.strip()
            if text and mds and mds != ds:
                await cognee.add([text], dataset_name=mds)
                await cognee.cognify(datasets=[mds])
        except Exception as exc:
            print(f"[friday-cognee] ingest error: {exc}", flush=True)
        finally:
            ingest_queue.task_done()


@asynccontextmanager
async def lifespan(_app: FastAPI):
    global _worker_task
    cognee.config.system_root_directory(str(_data_dir / "system"))
    cognee.config.data_root_directory(str(_data_dir / "data"))
    _worker_task = asyncio.create_task(_ingest_worker())
    try:
        yield
    finally:
        if _worker_task:
            _worker_task.cancel()


app = FastAPI(title="FRIDAY Cognee Memory Sidecar", lifespan=lifespan)


@app.get("/healthz")
async def healthz():
    return {
        "status": "ok",
        "llm_provider": os.environ.get("LLM_PROVIDER"),
        "llm_model": os.environ.get("LLM_MODEL"),
        "embedding_model": os.environ.get("EMBEDDING_MODEL"),
        "queued": ingest_queue.qsize(),
        "data_dir": str(_data_dir),
    }


@app.post("/v1/cognee/ingest")
async def ingest(req: IngestRequest):
    if not req.text.strip() or not req.dataset.strip():
        return {"queued": False}
    try:
        ingest_queue.put_nowait(req)
        return {"queued": True, "queue_depth": ingest_queue.qsize()}
    except asyncio.QueueFull:
        return {"queued": False, "reason": "queue_full"}


@app.post("/v1/cognee/search")
async def search(req: SearchRequest):
    q = req.query.strip()
    ds = [d.strip() for d in req.datasets if d.strip()]
    if not q or not ds:
        return {"results": []}
    results: list[str] = []
    for stype in (SearchType.SUMMARIES, SearchType.CHUNKS):
        try:
            hits = await cognee.search(
                query_type=stype,
                query_text=q,
                datasets=ds,
                top_k=max(1, min(12, req.limit)),
            )
            for h in hits or []:
                s = str(h).strip()
                if s and s not in results:
                    results.append(s)
            if results:
                break
        except Exception as exc:
            print(f"[friday-cognee] search ({stype}) error: {exc}", flush=True)
            continue
    return {"results": results[: max(1, min(12, req.limit))]}


if __name__ == "__main__":
    host = os.environ.get("FRIDAY_COGNEE_HOST", "127.0.0.1")
    port = int(os.environ.get("FRIDAY_COGNEE_PORT", "8765"))
    uvicorn.run(app, host=host, port=port, log_level="warning")
