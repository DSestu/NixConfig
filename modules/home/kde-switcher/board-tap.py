"""4-finger tap on the touchpad: invoke KWin's "Project Board Tap" action.

libinput drops taps with more than 3 fingers, so KWin never sees them: read the raw
evdev events instead (the user is in the `input` group). A tap is a touch that reached
4 fingers, lasted at most MAX_MS, barely moved and did not click. Measured on the
ASUP1415 pad: taps 106-120 ms with no movement; 4-finger swipes 150 ms+ and they travel.
"""
import subprocess
import sys

import evdev
from evdev import ecodes as e

MAX_MS = 200
MAX_MOVE = 0.06  # of the pad's width/height, per finger
BUSCTL = "@busctl@"


def touchpad():
    for path in evdev.list_devices():
        d = evdev.InputDevice(path)
        if e.BTN_TOOL_QUADTAP in d.capabilities().get(e.EV_KEY, []):
            return d
    sys.exit("board-tap: no touchpad reports 4 fingers")


def is_tap(ms, moved, quad, clicked):
    return quad and not clicked and ms <= MAX_MS and moved <= MAX_MOVE


assert is_tap(110, 0.0, True, False)
assert not is_tap(160, 0.2, True, False)   # a swipe
assert not is_tap(110, 0.0, False, False)  # 3 fingers
assert not is_tap(110, 0.0, True, True)    # a 4-finger click


def main():
    dev = touchpad()
    span = {c: max(1, dev.absinfo(c).max - dev.absinfo(c).min) for c in (e.ABS_MT_POSITION_X, e.ABS_MT_POSITION_Y)}
    slot, start, moved, t0, quad, clicked = 0, {}, 0.0, None, False, False
    for ev in dev.read_loop():
        if ev.type == e.EV_ABS:
            if ev.code == e.ABS_MT_SLOT:
                slot = ev.value
            elif ev.code == e.ABS_MT_TRACKING_ID and ev.value != -1:   # a new finger in this slot
                start.pop((slot, e.ABS_MT_POSITION_X), None)
                start.pop((slot, e.ABS_MT_POSITION_Y), None)
            elif ev.code in span:
                s = start.setdefault((slot, ev.code), ev.value)
                moved = max(moved, abs(ev.value - s) / span[ev.code])
        elif ev.type == e.EV_KEY:
            if ev.code == e.BTN_TOUCH and ev.value == 1:
                t0, quad, clicked, moved = ev.timestamp(), False, False, 0.0
                start.clear()
            elif ev.code == e.BTN_TOUCH and ev.value == 0 and t0 is not None:
                if is_tap((ev.timestamp() - t0) * 1000, moved, quad, clicked):
                    subprocess.run([BUSCTL, "--user", "call", "org.kde.kglobalaccel", "/component/kwin",
                                    "org.kde.kglobalaccel.Component", "invokeShortcut", "s", "Project Board Tap"])
                t0 = None
            elif ev.code == e.BTN_TOOL_QUADTAP and ev.value == 1:
                quad = True
            elif ev.code == e.BTN_LEFT and ev.value == 1:
                clicked = True


main()
