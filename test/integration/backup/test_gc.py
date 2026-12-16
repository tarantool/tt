import json
import os
import re

import pytest
from backup_helpers import backup_gc
from storage_helpers import (
    PREFIXED_STORAGE_BACKENDS,
    STORAGE_BACKENDS,
    FileStorage,
    add_shard,
    archive_key,
    days_ago,
    manifest_key,
    write_backup,
)

GC_OK = 0


def write_chain(storage, base_id, *ages):
    """Store a full backup plus one increment per extra age, in days."""
    ids = []
    for index, age in enumerate(ages):
        if index == 0:
            write_backup(storage, base_id, created=days_ago(age))
            ids.append(base_id)
            continue

        backup_id = f"{base_id}-inc{index}"
        write_backup(
            storage,
            backup_id,
            previous=ids[-1],
            base=base_id,
            backup_type="incremental",
            vclock_begin=index * 100,
            vclock_end=(index + 1) * 100,
            created=days_ago(age),
        )
        ids.append(backup_id)

    return ids


def gc_json(tt, storage, **kwargs):
    """Run gc, returning the parsed report."""
    rc, out = backup_gc(tt, storage.uri, fmt="json", **kwargs)
    assert rc == GC_OK, f"tt backup gc failed:\n{out}"

    return json.loads(out)


def deleted_backup_ids(report):
    return [deleted["backup_id"] for deleted in report["plan"]["backups"]]


def orphan_keys(report):
    return [orphan["key"] for orphan in report["plan"]["orphans"]]


@pytest.mark.parametrize("storage", STORAGE_BACKENDS, indirect=True)
def test_gc_without_retention_rule_is_noop(tt, storage):
    write_chain(storage, "2026-01-01-full", 60)
    write_chain(storage, "2026-02-01-full", 2)
    before = storage.keys()

    report = gc_json(tt, storage)

    assert report["plan"]["backups"] == []
    assert report["result"]["backups_deleted"] == 0
    assert storage.keys() == before
    assert any("no rule given" in note for note in report["plan"]["notes"])


@pytest.mark.parametrize("storage", STORAGE_BACKENDS, indirect=True)
def test_gc_keep_full_deletes_older_chains(tt, storage):
    write_chain(storage, "2026-01-01-full", 60)
    write_chain(storage, "2026-02-01-full", 30)
    write_chain(storage, "2026-02-20-full", 3)

    report = gc_json(tt, storage, keep_full=1)

    assert deleted_backup_ids(report) == ["2026-01-01-full", "2026-02-01-full"]
    assert report["result"]["backups_deleted"] == 2
    assert report["result"]["archives_deleted"] == 2
    assert storage.keys() == [
        archive_key("2026-02-20-full"),
        manifest_key("2026-02-20-full"),
    ]


@pytest.mark.parametrize("storage", STORAGE_BACKENDS, indirect=True)
def test_gc_cascade_deletes_the_whole_chain(tt, storage):
    write_chain(storage, "2026-01-01-full", 60, 59, 58)
    write_chain(storage, "2026-02-20-full", 3)

    report = gc_json(tt, storage, keep_full=1)

    # Newest first, so an interrupted run leaves a valid chain prefix.
    assert deleted_backup_ids(report) == [
        "2026-01-01-full-inc2",
        "2026-01-01-full-inc1",
        "2026-01-01-full",
    ]
    assert manifest_key("2026-01-01-full") not in storage.keys()
    assert archive_key("2026-01-01-full-inc2") not in storage.keys()


@pytest.mark.parametrize("storage", STORAGE_BACKENDS, indirect=True)
def test_gc_keep_days_holds_the_backups_a_kept_increment_needs(tt, storage):
    # Only the last increment is inside the window, but it cannot be recovered
    # without the full backup and the increments before it.
    write_chain(storage, "2026-01-01-full", 60, 59, 2)
    write_chain(storage, "2026-02-20-full", 1)
    before = storage.keys()

    report = gc_json(tt, storage, keep_days=7)

    assert report["plan"]["backups"] == []
    assert storage.keys() == before


@pytest.mark.parametrize("storage", STORAGE_BACKENDS, indirect=True)
def test_gc_keep_days_cuts_the_tail_after_the_last_kept_backup(tt, storage):
    # inc1 is inside the window, inc2 and inc3 are not.
    write_chain(storage, "2026-01-01-full", 60, 2, 40, 39)
    write_chain(storage, "2026-02-20-full", 1)

    report = gc_json(tt, storage, keep_days=7)

    assert deleted_backup_ids(report) == [
        "2026-01-01-full-inc3",
        "2026-01-01-full-inc2",
    ]
    assert manifest_key("2026-01-01-full") in storage.keys()
    assert manifest_key("2026-01-01-full-inc1") in storage.keys()


@pytest.mark.parametrize("storage", STORAGE_BACKENDS, indirect=True)
def test_gc_never_deletes_the_head_chain(tt, storage):
    # A single chain, far outside every window: gc still refuses to empty the
    # storage, and says so.
    write_chain(storage, "2026-01-01-full", 60, 59)
    before = storage.keys()

    report = gc_json(tt, storage, keep_days=1, keep_full=1)

    assert report["plan"]["backups"] == []
    assert storage.keys() == before
    assert any("newest manifest" in note for note in report["plan"]["notes"])
    assert any("never deletes every chain" in note for note in report["plan"]["notes"])


@pytest.mark.parametrize("storage", STORAGE_BACKENDS, indirect=True)
def test_gc_keeps_the_newest_recoverable_chain(tt, storage):
    # The newest manifest belongs to a tail whose full backup is gone. Protecting
    # only that one would delete every backup that can still be restored and keep
    # the one that cannot.
    write_chain(storage, "2026-01-01-full", 60, 59)
    write_backup(
        storage,
        "2026-03-01-orphan",
        previous="2026-02-28-full",
        base="2026-02-28-full",
        backup_type="incremental",
        vclock_begin=100,
        vclock_end=200,
        created=days_ago(1),
    )
    before = storage.keys()

    # A generous --orphan-age keeps the tail out of the stale-tail rule, so the
    # only thing under test is which chain the protections land on.
    report = gc_json(tt, storage, keep_days=7, orphan_age="72h")

    assert report["plan"]["backups"] == []
    assert storage.keys() == before
    assert any("recovered from" in note for note in report["plan"]["notes"])


def test_gc_keeps_archives_when_no_manifest_is_stored_yet(tt, tmp_path):
    # The first backup of a new cluster: archives are uploaded before the
    # manifest, so an empty manifests/ is not a storage full of garbage.
    storage = FileStorage(str(tmp_path / "backups"))
    first = archive_key("2026-02-28-first")
    storage.put(first, b"uploading")
    storage.set_age(first, 30)

    report = gc_json(tt, storage, keep_full=1, orphan_age="1h")

    assert orphan_keys(report) == []
    assert storage.keys() == [first]


def test_gc_rejects_negative_orphan_age(tt, tmp_path):
    storage = FileStorage(str(tmp_path / "backups"))
    write_chain(storage, "2026-01-01-full", 1)

    rc, out = backup_gc(tt, storage.uri, keep_full=1, orphan_age="-1h")

    assert rc != GC_OK
    assert "negative" in out.lower()


@pytest.mark.parametrize("storage", STORAGE_BACKENDS, indirect=True)
def test_gc_keeps_a_forked_chain(tt, storage):
    write_chain(storage, "2026-01-01-full", 60, 59)
    # A second increment on the same parent: diagnostic material for verify.
    write_backup(
        storage,
        "2026-01-01-full-fork",
        previous="2026-01-01-full",
        base="2026-01-01-full",
        backup_type="incremental",
        vclock_begin=100,
        vclock_end=200,
        created=days_ago(58),
    )
    write_chain(storage, "2026-02-20-full", 1)
    before = storage.keys()

    report = gc_json(tt, storage, keep_full=1, keep_days=7)

    assert report["plan"]["backups"] == []
    assert storage.keys() == before
    assert any("chain problems" in note for note in report["plan"]["notes"])


@pytest.mark.parametrize("storage", STORAGE_BACKENDS, indirect=True)
def test_gc_dry_run_deletes_nothing(tt, storage):
    write_chain(storage, "2026-01-01-full", 60, 59)
    write_chain(storage, "2026-02-20-full", 1)
    before = storage.keys()

    report = gc_json(tt, storage, keep_full=1, dry_run=True)

    assert report["dry_run"] is True
    assert "result" not in report or report["result"] is None
    assert deleted_backup_ids(report) == ["2026-01-01-full-inc1", "2026-01-01-full"]
    assert storage.keys() == before


@pytest.mark.parametrize("storage", STORAGE_BACKENDS, indirect=True)
def test_gc_deletes_a_stale_chain_without_its_full_backup(tt, storage):
    write_chain(storage, "2026-02-20-full", 1)
    # An increment whose full backup is gone: nothing can recover from it.
    write_backup(
        storage,
        "2026-01-05-orphan",
        previous="2026-01-01-full",
        base="2026-01-01-full",
        backup_type="incremental",
        vclock_begin=100,
        vclock_end=200,
        created=days_ago(40),
    )

    report = gc_json(tt, storage, keep_full=1, orphan_age="24h")

    assert deleted_backup_ids(report) == ["2026-01-05-orphan"]
    assert manifest_key("2026-01-05-orphan") not in storage.keys()


def test_gc_deletes_old_dangling_archive(tt, tmp_path):
    # Storage modification times can only be forged on the filesystem backend.
    storage = FileStorage(str(tmp_path / "backups"))
    write_chain(storage, "2026-02-20-full", 1)
    old = archive_key("2026-01-10-abandoned")
    young = archive_key("2026-02-19-abandoned")
    storage.put(old, b"dangling")
    storage.put(young, b"dangling")
    storage.set_age(old, 30)

    report = gc_json(tt, storage, keep_full=1, orphan_age="24h")

    assert orphan_keys(report) == [old]
    assert report["result"]["orphans_deleted"] == 1
    assert old not in storage.keys()
    assert young in storage.keys()


def test_gc_orphan_age_alone_is_refused(tt, tmp_path):
    # An age is no rule: alone it used to make a run that quietly deleted
    # nothing, which reads as "nothing is old enough".
    storage = FileStorage(str(tmp_path / "backups"))
    write_chain(storage, "2026-02-20-full", 1)
    dangling = archive_key("2026-01-10-abandoned")
    storage.put(dangling, b"dangling")
    storage.set_age(dangling, 30)

    rc, out = backup_gc(tt, storage.uri, orphan_age="5s")

    assert rc != GC_OK
    assert "pass --orphans, --keep-full or --keep-days" in out
    assert dangling in storage.keys()


def test_gc_orphans_without_retention_rule(tt, tmp_path):
    storage = FileStorage(str(tmp_path / "backups"))
    write_chain(storage, "2026-01-01-full", 60)
    write_chain(storage, "2026-02-20-full", 1)
    old = archive_key("2026-01-10-abandoned")
    young = archive_key("2026-02-19-abandoned")
    storage.put(old, b"dangling")
    storage.put(young, b"dangling")
    storage.set_age(old, 30)
    manifests = [key for key in storage.keys() if key.startswith("manifests/")]

    report = gc_json(tt, storage, orphans=True, orphan_age="24h")

    assert orphan_keys(report) == [old]
    assert deleted_backup_ids(report) == []
    assert report["result"]["orphans_deleted"] == 1
    assert old not in storage.keys()
    assert young in storage.keys()
    assert [key for key in storage.keys() if key.startswith("manifests/")] == manifests


def test_gc_zero_orphan_age_collects_every_dangling_archive(tt, tmp_path):
    storage = FileStorage(str(tmp_path / "backups"))
    write_chain(storage, "2026-01-01-full", 1)
    # Above every manifest and written just now: an upload in progress under
    # any positive age, a dangling archive like any other under zero.
    fresh = archive_key("2026-02-28-uploading")
    storage.put(fresh, b"dangling")

    report = gc_json(tt, storage, orphans=True, orphan_age="0")

    assert orphan_keys(report) == [fresh]
    assert fresh not in storage.keys()


def test_gc_keeps_archive_newer_than_every_manifest(tt, tmp_path):
    storage = FileStorage(str(tmp_path / "backups"))
    write_chain(storage, "2026-01-01-full", 60)
    # An upload in progress: archives land before the manifest that refers to
    # them, so an archive written within --orphan-age whose backup id is above
    # every manifest is not dangling.
    in_flight = archive_key("2026-02-28-uploading")
    storage.put(in_flight, b"uploading")

    report = gc_json(tt, storage, keep_full=1, orphan_age="24h")

    assert orphan_keys(report) == []
    assert in_flight in storage.keys()
    assert any("newer than the newest manifest" in note for note in report["plan"]["notes"])


def test_gc_collects_archive_newer_than_every_manifest_once_it_is_old(tt, tmp_path):
    storage = FileStorage(str(tmp_path / "backups"))
    write_chain(storage, "2026-01-01-full", 60)
    # The same archive after a gc run was killed between the manifest delete and
    # the archive delete: its id stays above every manifest forever, so the id
    # alone must not shield it once it is past --orphan-age.
    stranded = archive_key("2026-02-28-uploading")
    storage.put(stranded, b"uploading")
    storage.set_age(stranded, 30)

    report = gc_json(tt, storage, keep_full=1, orphan_age="24h")

    assert orphan_keys(report) == [stranded]
    assert report["result"]["orphans_deleted"] == 1
    assert stranded not in storage.keys()


@pytest.mark.skipif(
    os.getuid() == 0,
    reason="Skipping the test, it shouldn't run as root",
)
def test_gc_reports_partial_completion_when_a_delete_is_denied(tt, tmp_path):
    # A run that dies between the manifest delete and the archive delete has
    # already changed the storage. Reporting what it managed to do, and naming
    # the key it could not, is the difference between an operator who knows the
    # storage no longer matches the last successful report and one who does not.
    storage = FileStorage(str(tmp_path / "backups"))
    write_chain(storage, "2026-01-01-full", 60)
    write_chain(storage, "2026-02-20-full", 1)
    doomed = archive_key("2026-01-01-full")
    data = os.path.join(storage.root, "data")

    os.chmod(data, 0o555)
    try:
        rc, out = backup_gc(tt, storage.uri, keep_full=1)
    finally:
        os.chmod(data, 0o755)

    assert rc != GC_OK
    assert "Deleted 1 backup(s), 0 archive(s)" in out
    assert doomed in out
    assert manifest_key("2026-01-01-full") not in storage.keys()
    assert doomed in storage.keys()

    # The archive the interrupted run left behind is collectable: a later run
    # finishes the job instead of leaking it forever.
    storage.set_age(doomed, 30)
    report = gc_json(tt, storage, keep_full=1, orphan_age="24h")

    assert orphan_keys(report) == [doomed]
    assert doomed not in storage.keys()


@pytest.mark.parametrize("storage", PREFIXED_STORAGE_BACKENDS, indirect=True)
def test_gc_manages_a_prefixed_storage(tt, storage):
    # Two clusters can share one bucket under different prefixes. Every key gc
    # lists, plans and deletes is relative to the configured prefix, so a
    # prefixed storage must be collected exactly like a bare one - not read as
    # empty, which is indistinguishable from a working run that deletes nothing.
    write_chain(storage, "2026-01-01-full", 60)
    write_chain(storage, "2026-02-20-full", 1)

    report = gc_json(tt, storage, keep_full=1)

    assert deleted_backup_ids(report) == ["2026-01-01-full"]
    assert report["result"]["archives_deleted"] == 1
    assert storage.keys() == [
        archive_key("2026-02-20-full"),
        manifest_key("2026-02-20-full"),
    ]


def test_gc_table_reports_the_archive_count(tt, tmp_path):
    # The archive count is the operator's only pre-deletion size signal, and a
    # backup deletes one archive per shard rather than one archive.
    storage = FileStorage(str(tmp_path / "backups"))
    doomed = write_backup(storage, "2026-01-01-full", created=days_ago(60))
    add_shard(storage, doomed)
    write_chain(storage, "2026-02-20-full", 1)

    rc, out = backup_gc(tt, storage.uri, keep_full=1, dry_run=True)
    assert rc == GC_OK, out

    report = gc_json(tt, storage, keep_full=1, dry_run=True)
    planned = sum(len(deleted["archive_keys"]) for deleted in report["plan"]["backups"])

    assert planned == 2, report
    assert re.search(r"\bArchives:\s+(\d+)", out).group(1) == str(planned)


def test_gc_table_format(tt, tmp_path):
    storage = FileStorage(str(tmp_path / "backups"))
    write_chain(storage, "2026-01-01-full", 60)
    write_chain(storage, "2026-02-20-full", 1)

    rc, out = backup_gc(tt, storage.uri, keep_full=1, dry_run=True)

    assert rc == GC_OK, out
    assert not out.lstrip().startswith("{")
    assert "dry run" in out
    assert "2026-01-01-full" in out


def test_gc_invalid_format(tt, tmp_path):
    storage = FileStorage(str(tmp_path / "backups"))
    write_chain(storage, "2026-01-01-full", 1)

    rc, out = backup_gc(tt, storage.uri, keep_full=1, fmt="xml")

    assert rc != GC_OK
    assert "unsupported format" in out.lower()


def test_gc_rejects_negative_retention(tt, tmp_path):
    storage = FileStorage(str(tmp_path / "backups"))
    write_chain(storage, "2026-01-01-full", 1)

    rc, out = backup_gc(tt, storage.uri, keep_full=-1)

    assert rc != GC_OK
    assert "negative" in out.lower()


def test_gc_missing_backup_storage_flag(tt):
    rc, out = tt.exec("backup", "gc")

    assert rc != GC_OK
    assert "required" in out.lower()


def test_gc_timeout_expires(tt, tmp_path):
    storage = FileStorage(str(tmp_path / "backups"))
    write_chain(storage, "2026-01-01-full", 1)

    rc, out = backup_gc(tt, storage.uri, keep_full=1, timeout="1ns")

    assert rc != GC_OK
    assert "context deadline exceeded" in out.lower()
    # A run that timed out must not have deleted anything.
    assert storage.keys() == [
        archive_key("2026-01-01-full"),
        manifest_key("2026-01-01-full"),
    ]
