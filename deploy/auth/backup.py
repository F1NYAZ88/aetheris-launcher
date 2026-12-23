#!/usr/bin/python3
"""Online SQLite snapshot and the textures referenced by that exact snapshot."""
import datetime
import os
from pathlib import Path
import re
import shutil
import sqlite3
import tarfile
import tempfile
import time


def snapshot(state, target):
    with tempfile.TemporaryDirectory(dir=target) as tmp:
        tmp = Path(tmp)
        src = sqlite3.connect((state / "drasl.db").as_uri() + "?mode=ro", uri=True)
        dst = sqlite3.connect(tmp / "drasl.db")
        try:
            src.backup(dst, pages=128)
            if dst.execute("PRAGMA integrity_check").fetchall() != [("ok",)]:
                raise RuntimeError("SQLite integrity check failed")
            shutil.copyfile(state / "key.pkcs8", tmp / "key.pkcs8")
            for kind in ("skin", "cape"):
                (tmp / kind).mkdir()
                for (digest,) in dst.execute(f"SELECT DISTINCT {kind}_hash FROM players WHERE {kind}_hash IS NOT NULL AND {kind}_hash != ''"):
                    if not re.fullmatch("[0-9a-f]{64}", digest):
                        raise ValueError("Unexpected texture hash")
                    path = Path(kind) / (digest + ".png")
                    shutil.copyfile(state / path, tmp / path)
        finally:
            dst.close()
            src.close()

        archive = tmp / "snapshot.tar.gz"
        with tarfile.open(archive, "w:gz") as out:
            for name in ("drasl.db", "key.pkcs8", "skin", "cape"):
                out.add(tmp / name, arcname=name)
        stamp = datetime.datetime.now(datetime.timezone.utc).strftime("%Y%m%dT%H%M%SZ")
        final = target / ("drasl-" + stamp + ".tar.gz")
        os.replace(archive, final)
        print(final)


def backup(state, target):
    os.umask(0o077)
    target.mkdir(mode=0o700, parents=True, exist_ok=True)
    for attempt in range(3):
        try:
            snapshot(state, target)
            break
        except FileNotFoundError:
            # A user may have replaced a texture while we copied the database.
            if attempt == 2:
                raise
            time.sleep(2)
    for old in sorted(target.glob("drasl-????????T??????Z.tar.gz"))[:-14]:
        old.unlink()


if __name__ == "__main__":
    backup(Path("/var/lib/drasl"), Path("/var/backups/aetheris-drasl"))
