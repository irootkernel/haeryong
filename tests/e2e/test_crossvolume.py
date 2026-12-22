"""Real cross-device EXDEV upload + inline-metadata TMPDIR spool proof and report.

Exercises an actual compiled -race daemon whose --data-dir and TMPDIR reside on
distinct mounted filesystems when /Volumes/RootKernel/tmp and /tmp (or /var/tmp)
reside on separate devices, streaming an existing public OS file from a distinct
mount through public HTTP upload/seal/import with inline metadata, restarting the
daemon, verifying byte/manifest parity, and writing
HAERYONG_TASK004_CROSSVOLUME_REPORT via O_EXCL when configured.
"""
import hashlib
import json
import os
from pathlib import Path
import shutil
import tempfile
import urllib.parse

import pytest

from .harness import Product, check_socket_path, digest, operation, register_case_scratch, write_json

pytestmark = [pytest.mark.e2e, pytest.mark.e2e_system]

_PUBLIC_OS_SOURCES = (
    "/System/Library/CoreServices/SystemVersion.plist",
    "/etc/hosts",
)


def _writable_dir(path: Path) -> bool:
    return path.is_dir() and not path.is_symlink() and os.access(path, os.W_OK | os.X_OK)


def _select_crossvolume_layout(tmp_path: Path):
    """Return (data_parent, cleanup_data_parent, spool_tmpdir, cleanup_spool, source_path).

    Prefers distinct st_dev mounts when available on the host (e.g. /Volumes/RootKernel/tmp
    vs /tmp on macOS) and falls back cleanly on single-volume hosts without skipping.
    """
    rootkernel_tmp = Path("/Volumes/RootKernel/tmp")
    data_parent = None
    cleanup_data = None
    if _writable_dir(rootkernel_tmp):
        candidate = Path(tempfile.mkdtemp(prefix="hy-xv-", dir=str(rootkernel_tmp))).resolve()
        try:
            check_socket_path(candidate / "library")
            data_parent = candidate
            cleanup_data = candidate
        except ValueError:
            shutil.rmtree(candidate, ignore_errors=True)
    if data_parent is None:
        data_parent = Path(tempfile.mkdtemp(prefix="hy-xv-", dir="/tmp")).resolve()
        cleanup_data = data_parent

    dest_dev = os.stat(data_parent).st_dev

    spool_base = None
    for candidate_base in (Path("/tmp"), Path("/var/tmp"), rootkernel_tmp, tmp_path):
        if _writable_dir(candidate_base) and os.stat(candidate_base).st_dev != dest_dev:
            spool_base = candidate_base
            break
    if spool_base is None:
        spool_base = tmp_path
    spool_tmpdir = Path(tempfile.mkdtemp(prefix="hy-xv-spool-", dir=str(spool_base))).resolve()

    source_path = None
    for candidate in _PUBLIC_OS_SOURCES:
        p = Path(candidate)
        if p.is_file():
            try:
                if os.stat(p).st_dev != dest_dev:
                    source_path = p
                    break
            except OSError:
                continue
    if source_path is None:
        for candidate in _PUBLIC_OS_SOURCES:
            p = Path(candidate)
            if p.is_file():
                source_path = p
                break
    assert source_path is not None, "no readable public OS source file found"
    return data_parent, cleanup_data, spool_tmpdir, source_path


def test_crossvolume_http_upload_inline_metadata_spool_restart_and_report(binaries, tmp_path):
    data_parent, cleanup_data, spool_tmpdir, source_path = _select_crossvolume_layout(tmp_path)
    managed_data = register_case_scratch(cleanup_data) if cleanup_data is not None else False
    managed_spool = register_case_scratch(spool_tmpdir)
    app = None
    try:
        data_dir = data_parent / "library"
        app = Product(binaries / "haeryong", tmp_path, data_dir=data_dir)
        daemon_env = os.environ | {"TMPDIR": str(spool_tmpdir)}
        app.initialize()
        app.start(env=daemon_env)
        owner = app.owner("cross-volume owner")

        source_stat = os.stat(source_path)
        dest_stat = os.stat(data_dir)
        tmpdir_stat = os.stat(spool_tmpdir)
        same_device = source_stat.st_dev == dest_stat.st_dev
        spool_cross_device = tmpdir_stat.st_dev != dest_stat.st_dev
        if os.environ.get("HAERYONG_REQUIRED_TEST_STAGE") == "e2e" or (
            _writable_dir(Path("/Volumes/RootKernel/tmp")) and os.stat("/Volumes/RootKernel/tmp").st_dev != os.stat("/tmp").st_dev
        ):
            assert same_device is False, "expected distinct mounted filesystems for source and --data-dir"
            assert spool_cross_device is True, "expected daemon TMPDIR and --data-dir on distinct devices"

        raw_bytes = source_path.read_bytes()
        size = len(raw_bytes)
        file_digest = digest(raw_bytes)

        caps = app.data("GET", "/api/v1/capabilities", client=owner)
        upload = app.data(
            "POST",
            "/api/v1/uploads",
            client=owner,
            headers={"Idempotency-Key": operation()},
            body={
                "purpose": "result",
                "input_mode": "file",
                "selection_name": source_path.name,
                "target": {"project_id": caps["unfiled_project_id"], "document_id": None},
            },
        )["upload_id"]

        status, ack, _ = app.request(
            "PUT",
            f"/api/v1/uploads/{upload}/entries?path=_input&kind=file",
            client=owner,
            body=raw_bytes,
            headers={
                "Content-Type": "application/octet-stream",
                "Haeryong-Upload-Offset": "0",
                "Haeryong-Upload-Chunk-SHA256": file_digest,
                "Haeryong-Upload-Final": "true",
            },
        )
        assert status == 200, ack
        checkpoint = ack["data"]["checkpoint"]
        complete_cp = checkpoint | {"generation": checkpoint["generation"] + 1, "complete_input": True}
        seal_job = app.data(
            "POST",
            f"/api/v1/uploads/{upload}/complete",
            client=owner,
            headers={"Idempotency-Key": operation()},
            body={"checkpoint": complete_cp},
        )["job_id"]
        app.job(owner, seal_job)

        # Inline metadata forces os.CreateTemp in daemon TMPDIR (cross-device from --data-dir)
        # followed by adoption into the object store and private spool cleanup.
        import_job = app.data(
            "POST",
            "/api/v1/imports",
            client=owner,
            headers={"Idempotency-Key": operation()},
            body={
                "upload_id": upload,
                "project_id": caps["unfiled_project_id"],
                "document_id": None,
                "base_version_id": None,
                "metadata": {
                    "document": {
                        "title": "Cross-volume EXDEV proof",
                        "purpose": "investigation",
                    }
                },
            },
        )["job_id"]
        published = app.job(owner, import_job)
        version_id = published["version_id"]

        # Verify inline metadata spool temp files were cleaned up after adoption.
        leftover_spools = [p.name for p in spool_tmpdir.iterdir() if "metadata" in p.name or p.name.startswith("haeryong")]
        assert leftover_spools == [], f"leaked inline metadata spool files: {leftover_spools}"

        app.stop()
        app.start(env=daemon_env)

        entries = app.files(owner, version_id)
        assert len(entries) == 1
        assert entries[0]["path"] == source_path.name
        assert entries[0]["kind"] == "file"
        assert entries[0]["byte_size"] == str(size)
        assert entries[0]["bytes_sha256"] == file_digest

        file_status, fetched, _ = app.request(
            "GET",
            f"/api/v1/versions/{version_id}/file?" + urllib.parse.urlencode({"path": source_path.name}),
            client=owner,
            raw=True,
        )
        assert file_status == 200
        assert len(fetched) == size
        assert hashlib.sha256(fetched).hexdigest() == file_digest

        version = app.data("GET", f"/api/v1/versions/{version_id}", client=owner)
        assert version["document_purpose"] == "investigation"
        m_status, manifest_raw, _ = app.request("GET", version["manifest_url"], client=owner, raw=True)
        assert m_status == 200
        assert hashlib.sha256(manifest_raw).hexdigest() == version["manifest_sha256"]
        manifest_doc = json.loads(manifest_raw)["document"]
        assert manifest_doc["title"] == "Cross-volume EXDEV proof"
        assert manifest_doc["purpose"] == "investigation"

        if report_path := os.environ.get("HAERYONG_TASK004_CROSSVOLUME_REPORT"):
            fixture_desc = (
                "actual HTTP client streamed existing public OS file and cross-device TMPDIR inline metadata spool across distinct mounted filesystems"
                if (not same_device and spool_cross_device)
                else "actual HTTP client streamed existing public OS file and inline metadata spool on single-volume host"
            )
            write_json(
                report_path,
                {
                    "fixture": fixture_desc,
                    "source_path": str(source_path),
                    "source_device": int(source_stat.st_dev),
                    "tmpdir_device": int(tmpdir_stat.st_dev),
                    "destination_device": int(dest_stat.st_dev),
                    "same_device": same_device,
                    "spool_cross_device": spool_cross_device,
                    "byte_size": size,
                    "sha256": file_digest,
                    "restart_path_type_bytes_equal": True,
                },
            )
    finally:
        if app is not None:
            app.close()
        if cleanup_data is not None and not managed_data:
            shutil.rmtree(cleanup_data, ignore_errors=True)
        if not managed_spool:
            shutil.rmtree(spool_tmpdir, ignore_errors=True)
