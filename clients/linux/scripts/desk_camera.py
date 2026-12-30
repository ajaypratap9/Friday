"""Single local V4L2 stream. The only sink is a bounded in-process appsink."""
import ctypes
import errno
import fcntl
import os
from pathlib import Path
import re
import struct
import time

from desk_probe import cameras


class CameraError(RuntimeError):
    pass


def can_stream(cap: bytes) -> bool:
    # linux/videodev2.h, struct v4l2_capability. Device flags take precedence
    # over the aggregate driver flags (metadata siblings often share a driver).
    flags, device_flags = struct.unpack_from("=II", cap, 84)
    if flags & 0x80000000:  # V4L2_CAP_DEVICE_CAPS
        flags = device_flags
    return bool(flags & 0x04000000 and flags & (0x1 | 0x1000))


def capture_node():
    groups = cameras(Path("/sys/class"), Path("/dev")) or []
    if len(groups) != 1:
        raise CameraError("Connect exactly one camera, then retry setup.")
    for entry in groups[0]["nodes"]:
        name = entry["node"]
        if not re.fullmatch(r"video[0-9]+", name):
            continue
        path = "/dev/" + name
        try:
            with open(path, "rb", buffering=0, opener=lambda p, f: os.open(
                    p, f | os.O_NONBLOCK | os.O_NOFOLLOW)) as handle:
                caps = bytearray(104)
                fcntl.ioctl(handle, 0x80685600, caps)  # VIDIOC_QUERYCAP on Linux x86_64
                if can_stream(caps):
                    return path
        except PermissionError as exc:
            raise CameraError("Camera denied. Check device permissions, then retry.") from exc
        except OSError as exc:
            if exc.errno == errno.EBUSY:
                raise CameraError("Camera busy. Retry after the call.") from exc
            if exc.errno not in (errno.ENOTTY, errno.ENOENT, errno.ENODEV):
                raise CameraError("Camera query failed. Check the webcam and retry.") from exc
    raise CameraError("No streaming capture node. Check camera connection and privacy switch.")


class OpenWatch:
    """Yield on another open of the same device. Never inspect other processes."""
    def __init__(self, path):
        libc = ctypes.CDLL(None, use_errno=True)
        self.fd = libc.inotify_init1(os.O_NONBLOCK | os.O_CLOEXEC)
        if self.fd < 0 or libc.inotify_add_watch(self.fd, os.fsencode(path), 0x20) < 0:  # IN_OPEN
            self.close()
            raise CameraError("Cannot monitor camera availability. Camera released.")

    def changed(self):
        try:
            return bool(os.read(self.fd, 4096))
        except BlockingIOError:
            return False

    def close(self):
        if self.fd >= 0:
            os.close(self.fd)
            self.fd = -1


class Camera:
    """Use on the GTK main context. Readers share one immutable, short-lived frame."""
    def __init__(self):
        self.pipe = self.sink = self.watch = self.latest = None
        self.path = None
        self.sequence = 0
        self.fast = False
        self.rgb = None
        self.latency_ms = None

    def start(self, fast=False):
        self._start(capture_node(), fast)

    def _start(self, path, fast=False):
        # None is reserved for generated frames in the offline pipeline test.
        import gi
        gi.require_version("Gst", "1.0")
        from gi.repository import Gst
        Gst.init(None)
        self.gst = Gst
        self.path = path
        self.fast = fast
        self.started = self.last = time.monotonic()
        self.latency_ms = None
        source = "videotestsrc is-live=true" if path is None else "v4l2src name=cam"
        try:
            width, height, fps, fmt = (640,480,30,"RGB") if fast else (320,240,3,"GRAY8")
            rate = f"[1/1,{fps}/1]" if fast else f"{fps}/1"
            self.pipe = Gst.parse_launch(
                source + f" ! video/x-raw,width={width},height={height};video/x-raw "
                f"! videorate drop-only=true ! video/x-raw,framerate={rate} "
                f"! videoscale ! videoconvert ! video/x-raw,width={width},height={height},format={fmt} "
                "! appsink name=local sync=false max-buffers=1 drop=true enable-last-sample=false")
            if path:
                self.pipe.get_by_name("cam").set_property("device", path)
            self.sink = self.pipe.get_by_name("local")
            if self.pipe.set_state(Gst.State.PLAYING) == Gst.StateChangeReturn.FAILURE:
                self._check_bus()
                raise CameraError("Camera unavailable. Close other camera apps and retry.")
        except Exception:
            self.close()
            raise

    def _check_bus(self):
        gst = self.gst
        msg = self.pipe.get_bus().pop_filtered(gst.MessageType.ERROR | gst.MessageType.EOS)
        if msg:
            if msg.type == gst.MessageType.ERROR:
                err, _ = msg.parse_error()
                if err.matches(gst.ResourceError.quark(), gst.ResourceError.BUSY):
                    raise CameraError("Camera busy. Retry after the call.")
            raise CameraError("Camera stopped. Check access, camera format or active call.")

    def poll(self):
        self._check_bus()
        if self.watch and self.watch.changed():
            raise CameraError("Camera released for another app. Retry after the call.")
        sample = self.sink.emit("try-pull-sample", 0)
        now = time.monotonic()
        if sample:
            if self.latency_ms is None:
                if self.path:
                    self.watch = OpenWatch(self.path)
                self.latency_ms = round((now - self.started) * 1000)
            buf = sample.get_buffer()
            size = 640*480*3 if self.fast else 320*240
            if buf.get_size() != size:
                raise CameraError("Unexpected camera stride. Capture stopped.")
            self.sequence += 1
            self.last = now
            data = buf.extract_dup(0, size)
            if not self.fast:
                self.latest = (self.sequence, now, data)
                return
            # Charge time already spent in GStreamer against the freshness budget.
            clock = self.pipe.get_clock()
            if clock is None or buf.pts == self.gst.CLOCK_TIME_NONE:
                self.rgb = None
                return
            age = max(0, clock.get_time() - self.pipe.get_base_time() - buf.pts)/self.gst.SECOND
            stamp = now - age
            self.rgb = self.sequence, stamp, data
            if self.latest is None or stamp-self.latest[1] >= .32:
                import cv2
                import numpy as np
                image = np.frombuffer(data, dtype=np.uint8).reshape(480,640,3)
                small = cv2.resize(image, (320,240), interpolation=cv2.INTER_AREA)
                gray = cv2.cvtColor(small, cv2.COLOR_RGB2GRAY)
                self.latest = self.sequence, stamp, gray.tobytes()
        elif now - self.last > (5 if self.latency_ms is None else 2):
            raise CameraError("No fresh frames. Check webcam and retry.")

    def close(self):
        self.latest = self.sink = self.rgb = None
        self.fast = False
        if self.watch:
            self.watch.close()
            self.watch = None
        if self.pipe:
            self.pipe.set_state(self.gst.State.NULL)
            self.pipe = None
        self.path = None


def camera_key():
    """Bind LED approval to the local hardware path and model, without a serial."""
    from hashlib import sha256
    from desk_probe import read
    root = Path("/sys/class")
    groups = cameras(root, Path("/dev")) or []
    if len(groups) != 1:
        raise CameraError("Connect exactly one webcam, then retry setup.")
    device = (root / "video4linux" / groups[0]["nodes"][0]["node"] / "device").resolve()
    usb = next((p for p in device.parents if (p / "idVendor").exists()), device)
    identity = [str(usb), read(usb / "idVendor"), read(usb / "idProduct"), groups[0]["name"]]
    return sha256(repr(identity).encode()).hexdigest()
