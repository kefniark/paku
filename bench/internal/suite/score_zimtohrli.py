"""Adapter to the published Zimtohrli bindings. Input is one aligned PCM set."""
import json
import sys
from importlib.metadata import version

import numpy as np
import soxr
from zimtohrli import Pyohrli

for package, pin in (("zimtohrli", "0.2.1.post1"), ("soxr", "0.5.0.post1"), ("numpy", "2.2.6")):
    if version(package) != pin:
        raise SystemExit(f"expected {package}=={pin}")

rate, channels, count = map(int, sys.argv[1:])
pcm = np.frombuffer(sys.stdin.buffer.read(), dtype="<i2").reshape(count, -1, channels)
waves = pcm.astype(np.float32) / 32768
if rate != 48000:
    waves = np.stack([soxr.resample(w, rate, 48000, quality="VHQ") for w in waves])
# Keep relative levels intact, including any resampler overshoot.
# Reserve headroom in one step so small peak changes across codec versions
# do not alter the playback level used by the model.
peak = float(np.abs(waves).max())
gain = max(1.125, peak) if peak > 1 else 1.0
waves /= gain
metric = Pyohrli()
frames = waves.shape[1]
size = min(frames, 9600)
starts = list(range(0, frames - size, 2400)) + [frames - size]


def score(wave):
    pairs = list(zip(waves[0].T, wave.T))
    mean = sum(metric.distance(x, y) for x, y in pairs) / channels
    windows = ((metric.distance(x[i:i+size], y[i:i+size]), i, ch)
               for i in starts for ch, (x, y) in enumerate(pairs, 1))
    worst, start, channel = max(windows, key=lambda v: v[0])
    return dict(Distance=mean, WorstDistance=worst, DistanceMS=start / 48,
                DistanceChannel=channel, GainDivisor=gain)


print(json.dumps([score(w) for w in waves], allow_nan=False))
