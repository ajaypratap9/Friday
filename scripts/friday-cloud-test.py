"""One bounded, read-only production smoke test using the paired agent config."""
import sys
import time
import uuid
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]/"clients/linux/scripts"))
from desk_arrival import agent_config


def main():
    ns, url, token = agent_config()

    def request(method, path, body=None):
        status, data = ns["api_json"](url, token, method, path, body, timeout=8)
        if status != 200:
            raise RuntimeError(f"Coordinator HTTP {status}. Check pairing and D06 deployment.")
        return data

    # Refuse to dispatch to older releases without checkpoint support.
    request("GET", "/v1/desk/tasks")
    start = time.monotonic()
    response = request("POST", "/v1/chat/dispatch", {
        "request_id": "speed-" + str(uuid.uuid4()), "thread_id": "friday-browser-check",
        "prompt": "Get title of https://www.beunwrapd.in/", "purpose": "browser_task",
    })
    task = response.get("task_id", "")
    if not task.startswith("T-") or not task.replace("-", "").isalnum():
        raise RuntimeError("No task accepted")
    print(f"Cloud task {task} accepted in {(time.monotonic()-start)*1000:.0f} ms", flush=True)
    while time.monotonic()-start < 60:
        record = request("GET", "/v1/tasks/"+task)
        if record["state"] == "succeeded":
            receipt = record["steps"][0].get("receipt")
            if not receipt:
                raise RuntimeError("Result missing")
            print(f"Title received in {time.monotonic()-start:.2f} s including queue, startup, DNS and polling.")
            print("Title:", ascii(receipt[:120]))
            return
        if record["state"] not in ("queued", "running", "verifying"):
            raise RuntimeError("Stopped at " + ascii(record["state"]) + ". Check the Tasks tab.")
        time.sleep(.5)
    raise RuntimeError("Still unverified after 60 s. Check the same task before retrying.")


if __name__ == "__main__":
    try:
        main()
    except (ValueError, RuntimeError) as exc:
        sys.exit(str(exc))
    except Exception as exc:
        sys.exit("Cloud test unavailable (" + type(exc).__name__ + "). Check HTTPS access and pairing.")
