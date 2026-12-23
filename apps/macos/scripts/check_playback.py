#!/usr/bin/env python3
"""Stops a release whose libmpv can't play over HTTPS: plays a public stream
with the app's own libraries and certificates, and makes sure a server with a
bad certificate is still refused.

    check_playback.py "Wren TV.app"
"""
import ctypes
import os
import sys

STREAM = "https://devstreaming-cdn.apple.com/videos/streaming/examples/img_bipbop_adv_example_ts/master.m3u8"
EXPIRED = "https://expired.badssl.com/"
END_FILE, PLAYBACK_RESTART, NONE = 7, 21, 0


def plays(mpv, certs, url):
    """Whether the picture starts within half a minute."""
    h = ctypes.c_void_p(mpv.mpv_create())
    options = {"vo": "null", "ao": "null", "terminal": "no", "tls-ca-file": certs}
    for k, v in options.items():
        mpv.mpv_set_option_string(h, k.encode(), v.encode())
    if mpv.mpv_initialize(h) < 0:
        sys.exit("libmpv didn't start")
    mpv.mpv_command(h, (ctypes.c_char_p * 3)(b"loadfile", url.encode(), None))
    started = False
    for _ in range(300):
        event = mpv.mpv_wait_event(h, 0.1)[0]
        if event in (END_FILE, PLAYBACK_RESTART):
            started = event == PLAYBACK_RESTART
            break
    mpv.mpv_terminate_destroy(h)
    return started


def main(app):
    certs = os.path.join(app, "Contents", "Resources", "cacert.pem")
    if not os.path.exists(certs):
        sys.exit("the app has no cacert.pem, so nothing plays over HTTPS")
    # As the app loads it: conda's libmpv names two functions it doesn't have,
    # which only matter when listing audio devices. ctypes insists on finding
    # everything at once, so open it lazily by hand.
    dl = ctypes.CDLL(None)
    dl.dlopen.restype = ctypes.c_void_p
    dl.dlerror.restype = ctypes.c_char_p
    lib = os.path.join(app, "Contents", "Frameworks", "libmpv.2.dylib")
    handle = dl.dlopen(lib.encode(), os.RTLD_LAZY)
    if not handle:
        sys.exit(f"can't open libmpv: {dl.dlerror().decode()}")
    mpv = ctypes.CDLL(lib, handle=handle)
    mpv.mpv_create.restype = ctypes.c_void_p
    mpv.mpv_wait_event.restype = ctypes.POINTER(ctypes.c_int)
    mpv.mpv_wait_event.argtypes = [ctypes.c_void_p, ctypes.c_double]
    if not plays(mpv, certs, STREAM):
        sys.exit("the app's libmpv can't play over HTTPS")
    if plays(mpv, certs, EXPIRED):
        sys.exit("the app's libmpv accepts an expired certificate")
    print("checked playback over HTTPS")


if __name__ == "__main__":
    main(os.path.realpath(sys.argv[1]))
