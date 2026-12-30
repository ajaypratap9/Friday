#!/usr/bin/env python3
"""D00 benchmark. Run the passive probe, then a separate simulated event drill."""
import json
import math
import time
from collections import defaultdict
from typing import Callable

from desk_probe import probe


class Timings:
    """Store only aggregate durations, never frame contents, typed text or URLs."""

    def __init__(self, clock: Callable = time.monotonic):
        self.clock = clock
        self.pending = {}
        self.samples = defaultdict(list)
        self.failures = 0
        self.results = 0

    def begin(self, key: str, kind: str) -> None:
        if key in self.pending or kind not in ("camera_first_frame", "browser_action", "worker"):
            raise ValueError("invalid or duplicate span")
        self.pending[key] = kind, self.clock()

    def end(self, key: str, success: bool = True) -> None:
        kind, start = self.pending.pop(key)
        ms = (self.clock() - start) * 1000
        if kind == "worker":
            self.results += 1
            self.failures += int(not success)
        if success:
            self.samples[kind].append(ms)

    def report(self) -> dict:
        data = {"worker_results": self.results, "worker_failures": self.failures,
                "incomplete": len(self.pending)}
        for kind in ("camera_first_frame", "browser_action"):
            values = sorted(self.samples[kind])
            data[kind] = {"n": len(values)}
            for p in (50, 95):
                data[kind][f"p{p}_ms"] = (round(values[math.ceil(len(values)*p/100)-1], 2)
                                         if values else None)
        return data


def synthetic_drill() -> dict:
    now = 0.0
    spans = Timings(lambda: now)
    for i in range(30):
        spans.begin("job", "worker")
        spans.begin("open", "camera_first_frame")
        now += (20 + i) / 1000
        spans.end("open")
        spans.begin("click", "browser_action")
        now += (60 + 2*i) / 1000
        spans.end("click")
        spans.end("job", success=i != 7)
    return {"source": "SIMULATED · mock clock, no devices", **spans.report()}


if __name__ == "__main__":
    print(json.dumps({"passive_probe": probe()["baseline"], "fixture": synthetic_drill()}, indent=2))
