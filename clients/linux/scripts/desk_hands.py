"""Local MediaPipe helper. Binary RGB on stdin, compact landmark records on stdout."""
import json
import math
import os
from pathlib import Path
import subprocess
import sys
import time

ROOT = Path(os.environ.get("XDG_DATA_HOME") or Path.home()/".local/share")/"friday"/"hands"
MODEL = ROOT/"hand_landmarker.task"
PYTHON = ROOT/"venv/bin/python"
FRAME = 640*480*3


PREVIEW_SIZE = (352,264)
CHAINS = ((0,1,2,3,4),(0,5,6,7,8),(5,9,10,11,12),
          (9,13,14,15,16),(13,17,18,19,20),(17,0))


def live_preview(rgb, records, swap, selected, intent, fps):
    """Draw the exact frame used for inference. Landmarks are already mirrored."""
    import cv2
    import numpy as np
    w,h = PREVIEW_SIZE
    camera = np.frombuffer(rgb,np.uint8).reshape(480,640,3)
    image = cv2.flip(cv2.resize(camera,(w,h),interpolation=cv2.INTER_LINEAR),1)
    aa = cv2.LINE_AA
    white = (245,250,255)
    mint = (83,235,205)
    red = (255,75,93)
    gaps = []
    for side,score,points in records:
        if (len(points)!=21 or side not in ("Left","Right")
                or not all(math.isfinite(v) and abs(v)<5 for pt in points for v in pt)):
            continue
        if swap:
            side = "Right" if side=="Left" else "Left"
        tone = red if side==selected else mint
        coords = [(round(x*(w-1)),round(y*(h-1))) for x,y in points]
        for chain in CHAINS:
            cv2.polylines(image,[np.array([coords[i] for i in chain],np.int32)],False,(9,20,31),4,aa)
            cv2.polylines(image,[np.array([coords[i] for i in chain],np.int32)],False,tone,2,aa)
        cv2.line(image,coords[4],coords[8],white,2,aa)
        for i,pt in enumerate(coords):
            radius = 5 if i in (4,8) else 3
            cv2.circle(image,pt,radius+1,(12,23,36),-1,aa)
            cv2.circle(image,pt,radius,tone if i==8 else white,-1,aa)
        x,y = coords[0]
        x,y = max(3,min(w-99,x-42)),max(47,min(h-30,y+18))
        cv2.rectangle(image,(x,y-15),(x+93,y+4),(12,23,36),-1)
        cv2.putText(image,f"{side} {score:.0%}",(x+4,y),0,.43,tone,1,aa)
        gap = math.hypot((points[8][0]-points[4][0])*640,(points[8][1]-points[4][1])*480)
        gaps.append(f"{side[0]} gap {gap:.0f}px")
        if side == selected:
            # Visual thumb reticle & pinch proximity ring without overwriting coords[8].
            thumb = coords[4]
            cv2.circle(image, thumb, 7, (255, 200, 90) if gap < 36 else white, 1, aa)
    image[:25] //= 4
    image[-23:] //= 4
    upper = intent.upper()
    badge = (112, 225, 205) if any(k in upper for k in ("MOVE", "PINCH", "DRAG", "CLICK", "SCROLL", "SWITCH")) else white
    cv2.putText(image,intent[:34],(8,17),0,.46,badge,1,aa)
    cv2.putText(image,f"{fps:.0f} FPS",(w-68,17),0,.43,mint,1,aa)
    cv2.putText(image,"    ".join(gaps) or "Show your hand",(8,h-7),0,.43,white,1,aa)
    return image


class Landmarker:
    def __init__(self, viewer=False):
        import mediapipe as mp
        import numpy as np
        self.mp, self.np = mp, np
        vision = mp.tasks.vision
        self.model = vision.HandLandmarker.create_from_options(vision.HandLandmarkerOptions(
            base_options=mp.tasks.BaseOptions(model_asset_path=str(MODEL)),
            running_mode=vision.RunningMode.VIDEO, num_hands=2 if viewer else 1,
            min_hand_detection_confidence=.50, min_tracking_confidence=.50))
        self.last = -1
        self.slow = 0
        self.small = False

    def detect(self, rgb, stamp):
        start = time.monotonic()
        data = self.np.frombuffer(rgb, dtype=self.np.uint8).reshape(480,640,3)
        stride = 2 if self.small else 1
        image = self.mp.Image(image_format=self.mp.ImageFormat.SRGB,
                              data=self.np.ascontiguousarray(data[::stride,::-stride]))
        self.last = max(self.last+1, int(stamp*1000))
        result = self.model.detect_for_video(image, self.last)
        ms = (time.monotonic()-start)*1000
        if self.small:
            # Retry full resolution after sustained recovery, not on one fast frame.
            self.slow = self.slow+1 if ms<28 else 0
            if self.slow >= 90:
                self.small, self.slow = False,0
        else:
            self.slow = max(0,self.slow + (1 if ms > 65 else -1))
            if self.slow >= 6:
                self.small, self.slow = True,0
        return {"hands":[[side[0].category_name, side[0].score, [[p.x,p.y] for p in hand]]
                         for side,hand in zip(result.handedness,result.hand_landmarks) if side],
                "ms":round(ms,2), "width":640//stride}


class LocalHands:
    """One worker and one synchronous request at a time, called off the GTK loop."""
    def __init__(self, viewer):
        if not PYTHON.is_file() or not MODEL.is_file():
            raise FileNotFoundError("Run friday-setup-hands first")
        env = dict(os.environ)
        env.setdefault("GLOG_minloglevel", "2")
        env.setdefault("ABSL_MIN_LOG_LEVEL", "2")
        env.setdefault("TF_CPP_MIN_LOG_LEVEL", "2")
        self.proc = subprocess.Popen([str(PYTHON), "-I", "-u", str(Path(__file__).resolve()),
                                      "viewer" if viewer else "pointer"],
                                     stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                     stderr=subprocess.DEVNULL, env=env)

    def receive(self):
        line = self.proc.stdout.readline(16384)
        if not line:
            raise RuntimeError("Hand tracker stopped")
        return json.loads(line)

    def detect(self, frame):
        _, stamp, data = frame
        if len(data) != FRAME:
            raise ValueError("Unexpected camera frame size")
        self.proc.stdin.write((str(stamp)+"\n").encode())
        self.proc.stdin.write(data)
        self.proc.stdin.flush()
        return self.receive()

    def close(self):
        if self.proc.poll() is None:
            self.proc.kill()
        self.proc.wait()
        self.proc.stdin.close()
        self.proc.stdout.close()


def main(mode):
    model = Landmarker(mode == "viewer")
    try:
        if mode == "benchmark":
            # No camera needed. This measures only the no-hand inference path.
            samples = [model.detect(bytes(FRAME), i*.05)["ms"] for i in range(65)][5:]
            print(json.dumps({"input":"blank", "frames":len(samples),
                              "p95_ms":sorted(samples)[math.ceil(.95*len(samples))-1],
                              "reduced_resolution":model.small}))
            return
        print('{"ready":true}',flush=True)
        while header := sys.stdin.buffer.readline(64):
            rgb = sys.stdin.buffer.read(FRAME)
            if len(rgb) != FRAME:
                break
            print(json.dumps(model.detect(rgb,float(header)),allow_nan=False),flush=True)
    finally:
        model.model.close()


if __name__ == "__main__":
    main(sys.argv[1])
