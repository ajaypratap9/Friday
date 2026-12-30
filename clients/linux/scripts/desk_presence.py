"""Local-only D02 presence. No camera ownership, authentication or network I/O."""
from collections import deque
from pathlib import Path
import uuid

from desk_safety import atomic_write, state_dir


class Visits:
    """Durable at-most-once greeting. Only the current random ID survives restart."""
    def __init__(self):
        self.marker = state_dir() / "visit"
        try:
            self.visit = self.marker.read_text().strip()
        except FileNotFoundError:
            self.visit = ""
        except OSError:
            self.visit = "unknown"
        self.last = None
        self.since = None
        self.votes = deque(maxlen=5)
        self.reset_candidate()

    def reset_candidate(self):
        self.state = "Present" if self.visit else "Away"
        self.since = None
        self.votes.clear()

    def observe(self, now, count, owner=False):
        if count is None or (self.last is not None and not 0 < now - self.last <= 1.2):
            self.reset_candidate()
        self.last = now
        if count is None:
            return
        if bool(count) == bool(self.visit):
            self.reset_candidate()
            return
        if self.since is None:
            self.since = now
        if count:
            self.state = "Possible arrival"
            self.votes.append(count == 1 and owner)
            if now - self.since >= 1.5:
                visit = uuid.uuid4().hex
                atomic_write(self.marker, visit)
                personal = len(self.votes) == 5 and all(self.votes)
                self.visit = visit
                self.reset_candidate()
                return visit, personal
        else:
            self.state = "Possible departure"
            if now - self.since >= 30:
                atomic_write(self.marker, "")
                self.visit = ""
                self.reset_candidate()


def secret_store():
    import gi
    gi.require_version("Secret", "1")
    from gi.repository import Secret
    schema = Secret.Schema.new("io.friday.Desk", Secret.SchemaFlags.NONE,
                               {"purpose": Secret.SchemaAttributeType.STRING})
    return Secret, schema, {"purpose": "arrival-owner-v1"}


class Owner:
    """An optional visual similarity hint for the name only. Never authorizes an action."""
    def __init__(self):
        self.path = state_dir() / "owner.enc"
        self.reference = None

    def load(self):
        if not self.path.exists():
            return
        from cryptography.fernet import Fernet
        import numpy as np
        secret, schema, attrs = secret_store()
        service = secret.Service.get_sync(secret.ServiceFlags.OPEN_SESSION, None)
        # Never prompt the returning user or unlock a keyring automatically.
        for item in service.search_sync(schema, attrs, secret.SearchFlags.LOAD_SECRETS, None):
            value = item.get_secret()
            if value and not item.get_locked():
                raw = Fernet(value.get_text().encode()).decrypt(self.path.read_bytes())
                self.reference = np.frombuffer(raw, dtype="<f4")
                return

    def save(self, reference):
        from cryptography.fernet import Fernet
        key = Fernet.generate_key()
        blob = Fernet(key).encrypt(reference.astype("<f4").tobytes())
        secret, schema, attrs = secret_store()
        if not secret.password_store_sync(schema, attrs, secret.COLLECTION_DEFAULT,
                                          "FRIDAY local greeting key", key.decode(), None):
            raise RuntimeError("Keyring unavailable")
        atomic_write(self.path, blob.decode("ascii"))
        self.reference = reference

    def delete(self):
        self.reference = None
        self.path.unlink(missing_ok=True)
        secret, schema, attrs = secret_store()
        secret.password_clear_sync(schema, attrs, None)


class Detector:
    def __init__(self):
        import cv2
        import numpy
        self.cv, self.np = cv2, numpy
        cv2.setNumThreads(1)
        model = Path(__file__).with_name("models") / "face_detection_yunet_2023mar.onnx"
        self.net = cv2.FaceDetectorYN.create(str(model), "", (320, 240), .65)
        self.owner = Owner()
        try:
            self.owner.load()
        except Exception:
            self.owner.reference = None

    def feature(self, image, face):
        # Align eyes and nose before computing a local gradient descriptor.
        cv, np = self.cv, self.np
        points = face[4:10].reshape(3, 2)
        if face[2] < 62 or face[-1] < .93 or np.linalg.norm(points[1] - points[0]) < 22:
            return None
        matrix = cv.getAffineTransform(points, np.float32([[19, 23], [45, 23], [32, 36]]))
        crop = cv.warpAffine(image, matrix, (64, 64))
        if cv.Laplacian(crop, cv.CV_32F).var() < 24:
            return None
        # Eight unsigned gradient bins per 8x8 cell. No face image is stored.
        normalized = cv.equalizeHist(crop)
        dx = cv.Sobel(normalized, cv.CV_32F, 1, 0)
        dy = cv.Sobel(normalized, cv.CV_32F, 0, 1)
        magnitude, angle = cv.cartToPolar(dx, dy, angleInDegrees=True)
        bins = (angle // 22.5).astype(int) % 8
        cells = np.arange(64).reshape(8, 8).repeat(8, 0).repeat(8, 1)
        hist = np.bincount((8 * cells + bins).ravel(), weights=magnitude.ravel(),
                           minlength=512).reshape(64, 8)
        hist /= np.maximum(np.linalg.norm(hist, axis=1, keepdims=True), 1e-6)
        vector = hist.flatten()
        return vector / max(float(np.linalg.norm(vector)), 1e-8)

    def detect(self, pixels, unlocked, enrolling=False):
        gray = self.np.frombuffer(pixels, dtype="uint8").reshape((240, 320))
        if gray.std() < 7 or gray.mean() < 14 or gray.mean() > 242:
            return None, False, None
        _, faces = self.net.detect(self.cv.cvtColor(gray, self.cv.COLOR_GRAY2BGR))
        if faces is None or not len(faces):
            return 0, False, None
        face = faces[0]
        if len(faces) > 1:
            return len(faces), False, None
        if face[-1] < .84 or face[2] < 38:
            return None, False, None
        reference = self.owner.reference
        if not unlocked or (reference is None and not enrolling):
            return 1, False, None
        vec = self.feature(gray, face)
        similar = (vec is not None and reference is not None and vec.shape == reference.shape
                   and float(vec @ reference) >= .94)
        return 1, similar, vec if enrolling else None
