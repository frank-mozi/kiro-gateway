"""Build the public portable bundles (Windows, Linux, macOS) and one schema-1 update feed on Windows."""
import argparse
import base64
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tarfile
import tempfile
import zipfile


ROOT = Path(__file__).resolve().parents[1]
# windows/amd64 must come first: its binary signs the feed for every target.
TARGETS = (("windows", "amd64"), ("linux", "amd64"), ("linux", "arm64"), ("darwin", "amd64"), ("darwin", "arm64"))
PRODUCT = "kiro-gateway"


def sha(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def checksum(path):
    return f"{sha(path)}  {path.name}\n"


def install_archive(bundle, archive, goos):
    files = sorted(p for p in bundle.rglob("*") if p.is_file())
    if goos == "windows":
        with zipfile.ZipFile(archive, "x", zipfile.ZIP_DEFLATED) as z:
            for path in files:
                z.write(path, path.relative_to(bundle.parent))
    else:
        with tarfile.open(archive, "x:gz") as tar:
            for path in files:
                entry = tar.gettarinfo(str(path), path.relative_to(bundle.parent).as_posix())
                entry.mode = 0o755 if path == bundle / PRODUCT else 0o644
                with path.open("rb") as f:
                    tar.addfile(entry, f)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("version")
    parser.add_argument("--notices", type=Path, required=True, help="reviewed dependency-notices directory")
    parser.add_argument("--go", default="go")
    parser.add_argument("--key", type=Path, help="existing offline signing key outside build directories")
    parser.add_argument("--notes", required=True)
    args = parser.parse_args()
    if not re.fullmatch(r"(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)", args.version):
        parser.error("expected stable X.Y.Z")
    notices = args.notices.resolve(strict=True)
    key = args.key.resolve(strict=True) if args.key else None
    dest = ROOT / "dist" / f"portable-{args.version}"
    if dest.exists():
        parser.error(f"refusing to overwrite {dest}")
    subprocess.run(["npm.cmd", "--prefix", "frontend", "run", "build"], cwd=ROOT, check=True)
    dest.parent.mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory(dir=dest.parent) as work, tempfile.TemporaryDirectory() as secrets:
        out = Path(work) / dest.name
        feed = out / "update-feed"
        launcher = out / "windows-amd64" / PRODUCT / f"{PRODUCT}.exe"
        installs = []
        for goos, arch in TARGETS:
            bundle = out / f"{goos}-{arch}" / PRODUCT
            bundle.mkdir(parents=True)
            exe = PRODUCT + (".exe" if goos == "windows" else "")
            subprocess.run([args.go, "build", "-trimpath", "-ldflags",
                            f"-s -w -X main.Version={args.version}", "-o", str(bundle / exe),
                            "./backend/cmd/keirouter"], cwd=ROOT, check=True,
                           env=dict(os.environ, GOOS=goos, GOARCH=arch, CGO_ENABLED="0"))
            shutil.copytree(ROOT / "frontend/dist", bundle / "frontend/dist")
            shutil.copytree(notices, bundle / "dependency-notices")
            shutil.copyfile(ROOT / "LICENSE", bundle / "LICENSE")
            shutil.copyfile(ROOT / "deploy/PORTABLE.md", bundle / "DEPLOYMENT.md")
            if key is None:
                key = Path(secrets) / "publisher.key"
                subprocess.run([launcher, "release", "keygen", "--out", key], check=True)
            subprocess.run([launcher, "release", "publish", "--bundle", bundle, "--out", feed,
                            "--version", args.version, "--os", goos, "--arch", arch,
                            "--key", key, "--notes", args.notes], check=True)
            suffix = "zip" if goos == "windows" else "tar.gz"
            archive = out / f"{PRODUCT}_portable-{args.version}_{goos}_{arch}.{suffix}"
            install_archive(bundle, archive, goos)
            Path(str(archive) + ".sha256").write_text(checksum(archive), encoding="ascii")
            installs.append(archive)

        manifest = feed / "manifest.json"
        # Go's 64-byte Ed25519 private key stores the public key in its last 32 bytes.
        signing_key = base64.b64decode(key.read_bytes().strip(), validate=True)
        if len(signing_key) != 64:
            raise ValueError("invalid Ed25519 key length")
        public = base64.b64encode(signing_key[32:]).decode("ascii")
        (feed / "publisher-public-key.txt").write_text(public + "\n", encoding="ascii")
        subprocess.run(["node", "-e", """
const [manifest, x] = process.argv.slice(1);
const {payload,signature} = JSON.parse(require('fs').readFileSync(manifest));
const crypto = require('crypto');
const key = crypto.createPublicKey({key:{kty:'OKP',crv:'Ed25519',x:Buffer.from(x,'base64').toString('base64url')},format:'jwk'});
if (!crypto.verify(null, Buffer.from(payload,'base64'), key, Buffer.from(signature,'base64'))) process.exit(1);
""", manifest, public], check=True)
        payload = json.loads(base64.b64decode(json.loads(manifest.read_bytes())["payload"]))
        assets = [feed / a["file"] for a in payload["assets"]]
        for asset, spec in zip(assets, payload["assets"], strict=True):
            if sha(asset) != spec["sha256"]:
                raise ValueError(f"signed hash mismatch: {asset.name}")
        checks = feed / "checksums.txt"
        checks.write_text("".join(map(checksum, assets)), encoding="ascii")
        archive = out / f"{PRODUCT}_update-feed-{args.version}.zip"
        with zipfile.ZipFile(archive, "x") as z:
            for p in [manifest, feed / "publisher-public-key.txt", checks, *assets]:
                z.write(p, p.name)
        Path(str(archive) + ".sha256").write_text(checksum(archive), encoding="ascii")
        # Release-page checksums: full install packages plus the signed upgrade packages.
        (out / "SHA256SUMS.txt").write_text("".join(map(checksum, [*installs, *assets])), encoding="ascii")
        out.rename(dest)
    print(dest)


if __name__ == "__main__":
    main()
