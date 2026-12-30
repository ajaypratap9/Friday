"""Small offline speech helper. Text and PCM pass through pipes, never files."""
import ctypes as c
import subprocess
import sys
from pathlib import Path


def render(text):
    lib = c.CDLL("libespeak-ng.so.1")
    pcm = bytearray()

    @c.CFUNCTYPE(c.c_int, c.POINTER(c.c_short), c.c_int, c.c_void_p)
    def collect(samples, count, events):
        if samples and count > 0:
            pcm.extend(c.string_at(samples, count * 2))
        return 0

    rate = lib.espeak_Initialize(2, 0, None, 0)  # synchronous retrieval
    if rate <= 0:
        raise RuntimeError("eSpeak NG initialization failed")
    try:
        lib.espeak_SetSynthCallback(collect)
        if lib.espeak_SetVoiceByName(b"en-in+f3"):
            lib.espeak_SetVoiceByName(b"en+f3")
        lib.espeak_SetParameter(1, 158, 0)
        raw = text.encode("utf-8")
        if lib.espeak_Synth(raw, c.c_size_t(len(raw)+1), 0, 1, 0, 1, None, None) or not pcm:
            raise RuntimeError("No speech")
        return rate, pcm
    finally:
        lib.espeak_Terminate()


class Speech:
    def __init__(self):
        self.synth = self.player = None

    def stop(self):
        for proc in (self.player, self.synth):
            if proc is not None:
                if proc.poll() is None:
                    proc.terminate()
                    try:
                        proc.wait(timeout=.15)
                    except subprocess.TimeoutExpired:
                        proc.kill()
                        proc.wait()
        self.synth = self.player = None

    def play(self, text):
        self.stop()
        try:
            self.synth = subprocess.Popen([sys.executable, str(Path(__file__).resolve())],
                                          stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                          stderr=subprocess.DEVNULL)
            self.player = subprocess.Popen(["pw-play", "-"], stdin=self.synth.stdout,
                                           stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            self.synth.stdout.close()
            self.synth.stdin.write(text[:350].encode())
            self.synth.stdin.close()
            return True
        except OSError:
            self.stop()
            return False

    def failed(self):
        if self.player and self.player.poll() is not None:
            error = self.player.returncode != 0 or self.synth.poll() not in (0, None)
            self.stop()
            return error
        return False


if __name__ == "__main__":
    import wave
    rate, pcm = render(sys.stdin.read(350))
    with wave.open(sys.stdout.buffer, "wb") as output:
        output.setparams((1, 2, rate, len(pcm)//2, "NONE", ""))
        output.writeframes(pcm)
