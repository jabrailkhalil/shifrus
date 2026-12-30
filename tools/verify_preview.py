"""Check local extension ZIPs against committed Git bytes, without extracting.

    python3 tools/verify_preview.py --chrome chrome.zip --firefox firefox.zip

Use --ref TAG to compare with a local revision other than HEAD. Optionally add
--previous OLD_TAG to require a version-only change in both manifests.
SHA-256 digests are printed to stdout. No archives or checksum files are written.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import zipfile


ROOT = Path(__file__).resolve().parents[1]


def git(*args):
    return subprocess.check_output(["git", "-C", str(ROOT), *args],
                                   env=dict(os.environ, GIT_NO_LAZY_FETCH="1"))


def commit(ref):
    return git("rev-parse", "--verify", "--end-of-options", ref + "^{commit}").decode().strip()


def verify(path, firefox, ref, previous):
    names = git("ls-tree", "--name-only", ref + ":extension/src").decode().splitlines()
    manifest = "firefox/manifest.json" if firefox else "src/manifest.json"
    with zipfile.ZipFile(path) as archive:
        if sorted(archive.namelist()) != sorted(names):
            raise ValueError(f"{path.name}: extra, duplicate or missing files")
        for entry in archive.infolist():
            relative = manifest if entry.filename == "manifest.json" else "src/" + entry.filename
            expected = git("cat-file", "blob", ref + ":extension/" + relative)
            if entry.file_size != len(expected) or archive.read(entry) != expected:
                raise ValueError(f"{path.name}: {entry.filename} differs from Git")
        current = json.loads(archive.read("manifest.json"))
    version = current.pop("version")
    if previous:
        old = json.loads(git("cat-file", "blob", previous + ":extension/" + manifest))
        if old.pop("version") == version or old != current:
            raise ValueError(f"{path.name}: expected a version-only manifest change")
    print(hashlib.sha256(path.read_bytes()).hexdigest(), path.name, sep="  ")
    return version


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--chrome", type=Path, required=True)
    parser.add_argument("--firefox", type=Path, required=True)
    parser.add_argument("--ref", default="HEAD")
    parser.add_argument("--previous")
    args = parser.parse_args()
    try:
        ref = commit(args.ref)
        previous = commit(args.previous) if args.previous else None
        chrome = verify(args.chrome, False, ref, previous)
        firefox = verify(args.firefox, True, ref, previous)
        if chrome != firefox:
            raise ValueError("Manifest versions disagree")
        print(f"Verified Chrome and Firefox {chrome} against {ref}")
    except (OSError, KeyError, ValueError, RuntimeError, subprocess.CalledProcessError, zipfile.BadZipFile) as error:
        parser.error(str(error))


if __name__ == "__main__":
    main()
