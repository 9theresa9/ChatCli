"""Small deterministic PNG for the process and PTY tests."""
import struct
import zlib


def white_png():
    def chunk(tag, data):
        return (struct.pack(">I", len(data)) + tag + data
                + struct.pack(">I", zlib.crc32(tag + data)))
    header = struct.pack(">IIBBBBB", 8, 4, 8, 2, 0, 0, 0)
    pixels = (b"\0" + bytes([255]) * 24) * 4
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", header)
            + chunk(b"IDAT", zlib.compress(pixels)) + chunk(b"IEND", b""))
