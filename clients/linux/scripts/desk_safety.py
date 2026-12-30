"""Local-only cancellation boundary shared by the panel and Linux workers."""
import json
import os
from pathlib import Path
import tempfile
import time


def state_dir():
    return Path(os.getenv("XDG_STATE_HOME") or Path.home() / ".local/state") / "friday-desk"


def atomic_write(path, text):
    path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    fd, tmp = tempfile.mkstemp(dir=path.parent)
    try:
        with os.fdopen(fd, "w") as out:
            out.write(text)
            out.flush()
            os.fsync(out.fileno())
        os.replace(tmp, path)
        parent = os.open(path.parent, os.O_DIRECTORY)
        try:
            os.fsync(parent)
        finally:
            os.close(parent)
    finally:
        Path(tmp).unlink(missing_ok=True)


def checkpoint(reason, blocked):
    atomic_write(state_dir() / "boundary.json", json.dumps(dict(
        changed_ns=time.time_ns(), reason=reason, blocked=blocked)))


class LocalStop(Exception):
    pass


def boundary():
    try:
        raw = (state_dir() / "boundary.json").read_bytes()
        if json.loads(raw)["blocked"] is not False:
            raise LocalStop()
        return raw
    except FileNotFoundError:
        return b""
    except (OSError, KeyError, ValueError, TypeError) as exc:
        raise LocalStop() from exc


def stop_file():
    root = Path(os.getenv("XDG_STATE_HOME") or Path.home() / ".local/state")
    return Path(os.getenv("FRIDAY_PROFILE_DIR") or root / "friday-phase1") / "stop-state.json"


def stop_token():
    values = []
    for path in (stop_file(), state_dir() / "panel-stop"):
        try:
            values.append(path.read_bytes())
        except FileNotFoundError:
            values.append(b"")
        except OSError as exc:
            raise LocalStop() from exc
    return tuple(values)


def panel_stop():
    atomic_write(state_dir() / "panel-stop", str(time.time_ns()))


class ActionFence:
    """An old job cannot resume after a suspend/unplug/Stop cycle."""
    def __init__(self, watch_layout=False):
        self.watch_layout = watch_layout
        self.started = self.snapshot()

    def snapshot(self):
        stamp = None
        if self.watch_layout:
            try:
                stamp = (state_dir() / "layout-revision").read_bytes()
            except FileNotFoundError:
                pass
            except OSError as exc:
                raise LocalStop() from exc
        return boundary(), stop_token(), stamp

    def check(self):
        if self.snapshot() != self.started:
            raise LocalStop()
