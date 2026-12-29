"""Upgrade a user-owned, ad-hoc Mac app from this reviewed source build only."""
import argparse
import base64
import ctypes
import hashlib
import json
import os
from pathlib import Path
import plistlib
import re
import shutil
import struct
import subprocess
import sys
import tempfile

APP = "Nabu Desktop Commander.app"
BUNDLE_ID = "com.nabuxai.commander.mac"
CLI = Path("Contents/MacOS/nabu-commander")
GUI = Path("Contents/MacOS/NabuCommander")


class UpgradeError(RuntimeError):
    pass


def run(*args, timeout=30):
    result = subprocess.run(args, capture_output=True, text=True, timeout=timeout)
    if result.returncode:
        raise UpgradeError(f"{Path(args[0]).name} failed. {result.stderr.strip()[:400]}")
    return result.stdout + result.stderr


def version_number(text):
    if not isinstance(text, str) or not re.fullmatch(r"(?:0|[1-9][0-9]*)(?:\.(?:0|[1-9][0-9]*)){2}", text):
        raise UpgradeError("Expected a stable three-part version number.")
    return tuple(map(int, text.split(".")))


def installed_app():
    copies = [p for p in (Path("/Applications") / APP, Path.home() / "Applications" / APP)
              if p.exists() or p.is_symlink()]
    if not copies:
        raise UpgradeError("No installed app found. For a first install use Build-Mac.command.")
    if len(copies) != 1:
        raise UpgradeError("Found two installed copies. Choose which one to keep in Applications first.")
    return copies[0]


def public_pin(executable):
    """Verify every architecture in place, without running the installed CLI."""
    with executable.open("rb") as binary:
        length = os.fstat(binary.fileno()).st_size
        header = binary.read(8)
        if header[:4] != b"\xca\xfe\xba\xbe":
            return thin_public_pin(binary, 0, length)
        if len(header) != 8 or struct.unpack(">I", header[4:])[0] != 2:
            raise UpgradeError("Expected a universal Intel and Apple Silicon build.")
        table = binary.read(40)
        if len(table) != 40:
            raise UpgradeError("Missing architecture table.")
        slices = list(struct.iter_unpack(">5I", table))
        if {cpu for cpu, *_ in slices} != {0x01000007, 0x0100000C}:
            raise UpgradeError("Unsupported universal architectures.")
        end = 48
        pins = set()
        for cpu, _, offset, size, align in sorted(slices, key=lambda entry: entry[2]):
            if (offset < end or not 32 <= size <= 256 << 20 or align > 30
                    or offset % (1 << align) or offset + size > length):
                raise UpgradeError("Invalid universal architecture range.")
            end = offset + size
            pins.add(thin_public_pin(binary, offset, size, cpu))
        if len(pins) != 1:
            raise UpgradeError("The installed architectures have different update keys.")
        return pins.pop()


def thin_public_pin(binary, origin, length, expected_cpu=None):
    """Read the two Go symbols from this slice's Mach-O LC_SYMTAB."""
    def block(offset, size):
        if offset < 0 or size < 0 or offset + size > length:
            raise UpgradeError("Mac executable data outside its architecture.")
        binary.seek(origin + offset)
        raw = binary.read(size)
        if len(raw) != size:
            raise UpgradeError("Incomplete Mac executable.")
        return raw

    magic, cpu, _, kind, count, commands_size, _, _ = struct.unpack("<8I", block(0, 32))
    if (magic != 0xfeedfacf or cpu not in (0x01000007, 0x0100000C) or kind != 2
            or expected_cpu not in (None, cpu) or count > 256 or commands_size > 1 << 20):
        raise UpgradeError("Unsupported Mac executable format.")
    commands = block(32, commands_size)
    segments = []
    table = None
    pos = 0
    for _ in range(count):
        if pos + 8 > len(commands):
            raise UpgradeError("Missing Mac load command.")
        command, size = struct.unpack_from("<II", commands, pos)
        if size < 8 or size % 8 or pos + size > len(commands):
            raise UpgradeError("Invalid Mac load command.")
        if command == 0x19:  # LC_SEGMENT_64
            if size < 72:
                raise UpgradeError("Incomplete Mac segment.")
            segment = struct.unpack_from("<16s4Q", commands, pos + 8)
            if segment[3] + segment[4] > length:
                raise UpgradeError("Invalid Mac segment range.")
            segments.append(segment)
        elif command == 2:  # LC_SYMTAB
            if size != 24 or table is not None:
                raise UpgradeError("Invalid Mac symbol table.")
            table = struct.unpack_from("<4I", commands, pos + 8)
        pos += size
    if pos != len(commands) or table is None:
        raise UpgradeError("Missing Mac symbol table. Keep this app and use a signed release.")

    symoff, nsyms, stroff, strsize = table
    if (not 0 < nsyms <= 1_000_000 or not 0 < strsize <= 32 << 20
            or symoff < 32 + commands_size or symoff + 16 * nsyms > stroff):
        raise UpgradeError("Invalid Mac symbol table range.")
    strings = block(stroff, strsize)
    symbols = {}
    key = b"main.updatePublicKey"
    literal = key + b".str"
    # Mach-O nlist_64 entries use a string table index and a virtual address.
    for index, flags, section, _, address in struct.iter_unpack("<IBBHQ", block(symoff, 16 * nsyms)):
        if index >= strsize:
            raise UpgradeError("Invalid Mac symbol name offset.")
        if strings.startswith(b"_", index):
            index += 1
        if not strings.startswith(key, index):
            continue
        name = strings[index:index + len(literal) + 1].partition(b"\0")
        if not name[1] or name[0] not in (key, literal):
            continue
        # Only a defined section symbol is usable, never a debug or import entry.
        if flags & 0xee != 0x0e or not section or name[0] in symbols:
            raise UpgradeError("Ambiguous Mac update key symbol.")
        symbols[name[0]] = address
    if key not in symbols:
        raise UpgradeError("Cannot identify the existing public key. Keep this app and use a signed release.")

    def read(address, size):
        for name, base, span, offset, stored in segments:
            if name.rstrip(b"\0") not in (b"__DATA", b"__DATA_CONST", b"__TEXT"):
                continue
            start = address - base
            if 0 <= start and start + size <= span:
                if start >= stored:
                    return bytes(size)  # zero-initialized data
                if start + size <= stored:
                    return block(offset + start, size)
        raise UpgradeError("Cannot verify the existing public key location.")

    _, size = struct.unpack("<QQ", read(symbols[key], 16))
    if size == 0:
        return ""
    if size != 44 or literal not in symbols:
        raise UpgradeError("Cannot preserve the existing public key. Use a signed release.")
    pin = read(symbols[literal], size)
    try:
        decoded = base64.b64decode(pin, validate=True)
    except ValueError as exc:
        raise UpgradeError("The existing public key is invalid.") from exc
    if len(decoded) != 32 or base64.b64encode(decoded) != pin:
        raise UpgradeError("The existing public key is invalid.")
    return pin.decode("ascii")


def inspect_bundle(app):
    if app.name != APP or app.resolve(strict=True) != app or not app.is_dir():
        raise UpgradeError("Choose a real, installed Commander app, without links.")
    info = app / "Contents/Info.plist"
    for path in (app, info, app / CLI, app / GUI):
        if (path.resolve(strict=True) != path or path.stat().st_uid != os.getuid()
                or (path != app and not path.is_file())):
            raise UpgradeError("Only an intact application owned by this Mac user can be upgraded.")
    plist = plistlib.loads(info.read_bytes())
    if plist.get("CFBundleIdentifier") != BUNDLE_ID or plist.get("CFBundleExecutable") != GUI.name:
        raise UpgradeError("Unexpected app identity.")
    version = plist.get("CFBundleShortVersionString")
    version_number(version)
    run("/usr/bin/codesign", "--verify", "--deep", "--strict", app)
    signature = run("/usr/bin/codesign", "--display", "--verbose=4", app)
    if ("Signature=adhoc" not in signature.splitlines()
            or "Identifier=" + BUNDLE_ID not in signature.splitlines()
            or "Authority=" in signature):
        raise UpgradeError("This app has a different signing identity. Keep it and install a verified release from the same publisher.")
    pin = public_pin(app / CLI)
    # The signed app's CodeDirectory covers executable code and the resource seal.
    code_hash = re.search(r"^CDHash=([a-fA-F0-9]{40,64})$", signature, re.M)
    if not code_hash:
        raise UpgradeError("Missing code signature fingerprint.")
    return version, pin, code_hash[1]


def snapshot(app, next_version):
    old, pin, fingerprint = inspect_bundle(app)
    if version_number(old) >= version_number(next_version):
        raise UpgradeError(f"Installed version {old} is already at least {next_version}. Nothing changed.")
    ident = json.dumps([str(app), app.stat().st_ino, old, pin, fingerprint])
    return old, pin, hashlib.sha256(ident.encode()).hexdigest()


def verify_candidate(app, version, pin):
    candidate = inspect_bundle(app)
    if candidate[:2] != (version, pin):
        raise UpgradeError("The new app's version or update key differs from the reviewed build.")
    status = json.loads(run(app / CLI, "update", "--status"))
    expected = hashlib.sha256(base64.b64decode(pin)).hexdigest() if pin else None
    if (status.get("version") != version or status.get("mode") != ("pinned" if pin else "manual")
            or status.get("public_key_sha256") != expected):
        raise UpgradeError("The bundled agent failed its offline version or signing key check.")
    return candidate


def exchange(first, second):
    # Both directories are on the same volume. No window with a missing app,
    # and the old app is retained under the private backup directory.
    swap = ctypes.CDLL(None, use_errno=True).renamex_np
    swap.argtypes = [ctypes.c_char_p, ctypes.c_char_p, ctypes.c_uint]
    swap.restype = ctypes.c_int
    if swap(os.fsencode(first), os.fsencode(second), 0x00000002):  # RENAME_SWAP
        number = ctypes.get_errno()
        raise OSError(number, os.strerror(number))


def local_publisher_pin():
    path = Path.home() / "Library/Application Support/NabuCommander/Publisher/mac-ota-public.txt"
    if (path.resolve(strict=True) != path or not path.is_file() or path.stat().st_size != 44
            or path.stat().st_uid != os.getuid() or path.stat().st_mode & 0o022):
        raise UpgradeError("Could not verify the local publisher pin.")
    pin = path.read_text(encoding="ascii")
    key = base64.b64decode(pin, validate=True)
    if len(key) != 32 or base64.b64encode(key).decode("ascii") != pin:
        raise UpgradeError("Invalid local publisher pin.")
    return pin


def replace(app, built, version, expected, session, enable_auto=False):
    old, pin, current = snapshot(app, version)
    if expected != current:
        raise UpgradeError("The installed app changed during the build. Start again.")
    original_pin = pin
    if enable_auto and not pin:
        pin = local_publisher_pin()
    original_inode = app.stat().st_ino
    candidate = verify_candidate(built, version, pin)
    folder = Path(tempfile.mkdtemp(prefix=f".nabu-backup-{old}-", dir=app.parent))
    backup = folder / APP
    swapped = False
    try:
        run("/usr/bin/ditto", built, backup, timeout=90)
        if verify_candidate(backup, version, pin) != candidate:
            raise UpgradeError("The staged app differs from the local build.")
        staged_inode = backup.stat().st_ino
        if not session("review", app, old, version, *(["auto"] if enable_auto else [])):
            print("Upgrade cancelled. The existing app is unchanged.")
            return
        if (snapshot(app, version)[2] != expected or backup.stat().st_ino != staged_inode
                or inspect_bundle(backup) != candidate):
            raise UpgradeError("The app changed during review. Nothing was replaced.")
        if enable_auto and not original_pin and local_publisher_pin() != pin:
            raise UpgradeError("Local publisher changed during review.")
        session("idle", app)
        exchange(app, backup)
        swapped = True
        print("Previous app retained at", backup, flush=True)
        try:
            if verify_candidate(app, version, pin) != candidate:
                raise UpgradeError("The installed copy does not match the staged app.")
            session("launch", app, *(["auto"] if enable_auto else []))
        except Exception:
            # Do not swap under a running app or overwrite another user's change.
            session("idle", app)
            if (app.lstat().st_ino != staged_inode or backup.lstat().st_ino != original_inode
                    or inspect_bundle(backup)[:2] != (old, original_pin)):
                raise UpgradeError(f"Could not verify rollback. Previous app retained at {backup}")
            exchange(app, backup)
            swapped = False
            print("Restored the previous app. Reopen it from Applications.", file=sys.stderr)
            raise
        print(f"Opened Commander {version} from {app}. Check the active profile under Connection.")
    finally:
        # Even if the process was interrupted between exchange() and the
        # bookkeeping above, never delete a directory holding the original.
        if not swapped and (not backup.exists() or backup.lstat().st_ino != original_inode):
            shutil.rmtree(folder, ignore_errors=True)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("version")
    parser.add_argument("--install", type=Path)
    parser.add_argument("--expected")
    parser.add_argument("--enable-auto", action="store_true")
    args = parser.parse_args()
    if sys.platform != "darwin" or os.getuid() == 0:
        raise UpgradeError("Run as the signed-in Mac user.")
    app = installed_app()
    if not args.install:
        _, pin, expected = snapshot(app, args.version)
        print(expected + ":" + pin)
        return
    with tempfile.TemporaryDirectory() as temp:
        helper = Path(temp) / "NabuUpgrade"
        run("/usr/bin/xcrun", "swiftc", "-swift-version", "5",
            Path(__file__).with_name("UpgradeSession.swift"), "-o", helper, timeout=180)

        def session(action, *params):
            result = subprocess.run([helper, action, *params], timeout=300 if action == "review" else 30)
            if action == "review" and result.returncode == 2:
                return False
            if result.returncode:
                raise UpgradeError("Could not verify the active app. Close Commander and check the reported backup path.")
            return True

        replace(app, args.install, args.version, args.expected, session, args.enable_auto)


if __name__ == "__main__":
    try:
        main()
    except (OSError, RuntimeError, subprocess.TimeoutExpired, ValueError, struct.error, plistlib.InvalidFileException) as exc:
        sys.exit("Commander upgrade stopped. " + str(exc))
