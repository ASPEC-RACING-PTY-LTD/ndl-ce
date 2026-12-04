import { HostDiskPanel } from "../components/HostDisk";
import { R2BucketsPanel } from "../components/R2Buckets";
import { StatusBadge } from "../components/StatusBadge";
import { DeleteButton } from "../components/DeleteButton";
import { useEffect, useState } from "react";
import {
  createPool,
  createVolume,
  attachDistributed,
  createDistributedOSD,
  createISCSI,
  createLVM,
  createNFS,
  createSMB,
  createZFS,
  datastoreRuntime,
  distributedRuntime,
  importZFS,
  listImages,
  listPhysicalDisks,
  listPools,
  listVolumes,
  lvmRuntime,
  uploadImage,
  zfsRuntime,
} from "../api/client";
import type { PhysicalDisk } from "../api/client";
import type { DatastoreRuntime, DistributedRuntime, LibraryItem, LVMRuntime, StoragePool, StorageVolume, ZFSRuntime } from "../api/phase3";
import { Field } from "../components/Field";
import { LoadingState } from "../components/EmptyState";
import { PageHeader, SectionScopeProvider } from "../components/PageHeader";
import { StorageManagePage } from "./StorageManagePage";
import { formatBytes } from "../format";
import { hasGrant } from "../rbac";
import { useSession } from "../session";
import { CapacityBar } from "../ui/CapacityBar";
import { Dialog } from "../ui/Dialog";
import { SelectionCard } from "../ui/SelectionCard";
import { ErrorNotice } from "../components/ErrorNotice";

function capacityLabel(value: number | null | undefined, status: string): string {
  if (status === "unavailable") {
    return "Unavailable";
  }
  if (value == null) {
    return "Not reported";
  }
  return formatBytes(value);
}

function physicalUsedBytes(p: StoragePool): number | null {
  if (p.physical_used_bytes != null) {
    return p.physical_used_bytes;
  }
  if (p.total_bytes == null || p.usable_bytes == null) {
    return null;
  }
  return Math.max(p.total_bytes - p.usable_bytes, 0);
}

function overcommitNote(p: StoragePool): string | null {
  if (p.provisioned_bytes == null || p.total_bytes == null || p.total_bytes <= 0) {
    return null;
  }
  if (p.provisioned_bytes <= p.total_bytes) {
    return null;
  }
  return `Logical provisioned ${formatBytes(p.provisioned_bytes)} / Physical capacity ${formatBytes(p.total_bytes)}. Sparse volumes share physical space and are not a reservation.`;
}

export function StoragePage() {
  const session = useSession();
  const user = session.status === "ready" ? session.user : null;
  const mutate = hasGrant(user, "storage.pool.create");
  const volumeCreate = hasGrant(user, "storage.volume.create");
  const imageUpload = hasGrant(user, "storage.image.upload");
  const [pools, setPools] = useState<StoragePool[]>([]);
  const [defaultPath, setDefaultPath] = useState("/var/lib/ndl/storage/local");
  const [selected, setSelected] = useState<string>("");
  const [volumes, setVolumes] = useState<StorageVolume[]>([]);
  const [images, setImages] = useState<LibraryItem[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [name, setName] = useState("local");
  const [path, setPath] = useState("/var/lib/ndl/storage/local");
  const [volClass, setVolClass] = useState("vm-disk");
  const [volSizeGiB, setVolSizeGiB] = useState("10");
  const [kind, setKind] = useState("iso");
  const [file, setFile] = useState<File | null>(null);
  const [busy, setBusy] = useState(false);
  const [zfs, setZfs] = useState<ZFSRuntime | null>(null);
  const [zfsName, setZfsName] = useState("tank");
  const [zfsGUID, setZfsGUID] = useState("");
  const [zfsDisk, setZfsDisk] = useState("");
  const [lvm, setLvm] = useState<LVMRuntime | null>(null);
  const [lvmName, setLvmName] = useState("ndlvg");
  const [lvmDisk, setLvmDisk] = useState("");
  const [datastores, setDatastores] = useState<DatastoreRuntime | null>(null);
  const [nfsName, setNfsName] = useState("nfs-iso");
  const [nfsLocator, setNfsLocator] = useState("");
  const [smbName, setSmbName] = useState("smb-iso");
  const [smbLocator, setSmbLocator] = useState("");
  const [smbUser, setSmbUser] = useState("");
  const [smbPass, setSmbPass] = useState("");
  const [iscsiName, setIscsiName] = useState("iscsi-lun");
  const [iscsiIQN, setIscsiIQN] = useState("");
  const [iscsiPortal, setIscsiPortal] = useState("");
  const [distributed, setDistributed] = useState<DistributedRuntime | null>(null);
  const [distName, setDistName] = useState("ceph");
  const [distLocator, setDistLocator] = useState("");
  const [distUser, setDistUser] = useState("admin");
  const [distKey, setDistKey] = useState("");
  const [osdDisk, setOsdDisk] = useState("");
  const [addKind, setAddKind] = useState<string | null>(null);
  const [loadState, setLoadState] = useState<"collecting" | "ready" | "unavailable">("collecting");
  const [hostDisks, setHostDisks] = useState<PhysicalDisk[]>([]);

  async function reload() {
    const listed = await listPools();
    setPools(listed.items ?? []);
    if (listed.default_path) {
      setDefaultPath(listed.default_path);
      if (!path) {
        setPath(listed.default_path);
      }
    }
    const first = selected || listed.items?.[0]?.id || "";
    if (first && !selected) {
      setSelected(first);
    }
    const poolId = first;
    const [vols, imgs, runtime, lvmStatus, dsStatus, distStatus, disks] = await Promise.all([
      listVolumes(poolId),
      listImages(poolId),
      zfsRuntime().catch(() => null),
      lvmRuntime().catch(() => null),
      datastoreRuntime().catch(() => null),
      distributedRuntime().catch(() => null),
      listPhysicalDisks().catch(() => ({ items: [] as PhysicalDisk[] })),
    ]);
    setVolumes(vols);
    setImages(imgs);
    setZfs(runtime);
    setLvm(lvmStatus);
    setDatastores(dsStatus);
    setDistributed(distStatus);
    setHostDisks(disks.items ?? []);
    setLoadState("ready");
  }

  useEffect(() => {
    let cancelled = false;
    void reload().catch((err) => {
      if (!cancelled) {
        setLoadState("unavailable");
        setError(err instanceof Error ? err.message : "Unavailable");
      }
    });
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (!selected) {
      return;
    }
    void Promise.all([listVolumes(selected), listImages(selected)])
      .then(([vols, imgs]) => {
        setVolumes(vols);
        setImages(imgs);
      })
      .catch(() => undefined);
  }, [selected]);

  const pool = pools.find((p) => p.id === selected) ?? pools[0];
  const firstRun = loadState === "ready" && pools.length === 0;

  async function onCreatePool() {
    setBusy(true);
    setError(null);
    try {
      const created = await createPool({ name, path: path || defaultPath });
      setSelected(created.id);
      await reload();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Create failed");
    } finally {
      setBusy(false);
    }
  }

  async function onImportZFS() {
    setBusy(true);
    setError(null);
    try {
      const created = await importZFS({ guid: zfsGUID, name: zfsName });
      setSelected(created.id);
      await reload();
    } catch (err) {
      setError(err instanceof Error ? err.message : "ZFS import failed");
    } finally {
      setBusy(false);
    }
  }

  async function onCreateZFS() {
    setBusy(true);
    setError(null);
    try {
      const created = await createZFS({ name: zfsName, disks: [zfsDisk] });
      setSelected(created.id);
      await reload();
    } catch (err) {
      setError(err instanceof Error ? err.message : "ZFS create failed");
    } finally {
      setBusy(false);
    }
  }

  async function onCreateLVM() {
    setBusy(true);
    setError(null);
    try {
      const created = await createLVM({ name: lvmName, disks: [lvmDisk] });
      setSelected(created.id);
      await reload();
    } catch (err) {
      setError(err instanceof Error ? err.message : "LVM create failed");
    } finally {
      setBusy(false);
    }
  }

  async function onCreateNFS() {
    setBusy(true);
    setError(null);
    try {
      const created = await createNFS({ name: nfsName, locator: nfsLocator });
      setSelected(created.id);
      await reload();
    } catch (err) {
      setError(err instanceof Error ? err.message : "NFS add failed");
    } finally {
      setBusy(false);
    }
  }

  async function onCreateSMB() {
    setBusy(true);
    setError(null);
    try {
      const created = await createSMB({ name: smbName, locator: smbLocator, username: smbUser, password: smbPass });
      setSmbPass("");
      setSelected(created.id);
      await reload();
    } catch (err) {
      setError(err instanceof Error ? err.message : "SMB add failed");
    } finally {
      setBusy(false);
    }
  }

  async function onCreateISCSI() {
    setBusy(true);
    setError(null);
    try {
      const created = await createISCSI({ name: iscsiName, iqn: iscsiIQN, portal: iscsiPortal });
      setSelected(created.id);
      await reload();
    } catch (err) {
      setError(err instanceof Error ? err.message : "iSCSI add failed");
    } finally {
      setBusy(false);
    }
  }

  async function onAttachDistributed() {
    setBusy(true);
    setError(null);
    try {
      const created = await attachDistributed({
        name: distName,
        locator: distLocator,
        user: distUser,
        cephx_key: distKey,
      });
      setDistKey("");
      setSelected(created.id);
      await reload();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Distributed attach failed");
    } finally {
      setBusy(false);
    }
  }

  async function onCreateOSD() {
    setBusy(true);
    setError(null);
    try {
      await createDistributedOSD({ disk: osdDisk, pool_id: selected || undefined });
      setOsdDisk("");
      await reload();
    } catch (err) {
      setError(err instanceof Error ? err.message : "OSD bring-up failed");
    } finally {
      setBusy(false);
    }
  }

  async function onCreateVolume() {
    if (!pool) {
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const gib = Number(volSizeGiB);
      await createVolume({
        pool_id: pool.id,
        class: volClass,
        size_bytes: Math.round(gib * 1024 * 1024 * 1024),
      });
      await reload();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Create failed");
    } finally {
      setBusy(false);
    }
  }

  async function onUpload() {
    if (!pool || !file) {
      return;
    }
    setBusy(true);
    setError(null);
    try {
      await uploadImage(pool.id, kind, file);
      await reload();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Upload failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="page page-wide" aria-labelledby="storage-heading">
      <PageHeader
        id="storage-heading"
        title="Storage"
        kicker="Existing pools first. Directory remains the default. The host root disk is never used accidentally."
        actions={
          mutate && loadState === "ready" && !firstRun ? (
            <button className="btn btn-primary" type="button" onClick={() => setAddKind("pick")}>
              Add storage
            </button>
          ) : null
        }
      />
      {error ? (
        <ErrorNotice error={error} />
      ) : null}
      {firstRun || addKind ? (
      <Dialog
        open={firstRun || Boolean(addKind)}
        title={firstRun ? "First storage pool" : "Add storage"}
        wide
        onClose={() => setAddKind(null)}
      >
      {addKind === "pick" ? (
        <div className="content-grid">
          {[
            { id: "directory", title: "Directory", desc: "Local filesystem pool" },
            { id: "zfs", title: "ZFS", desc: "Import or create on extra disks" },
            { id: "lvm", title: "LVM-thin", desc: "Thin pool on extra disks" },
            { id: "network", title: "NFS / SMB / iSCSI", desc: "Network storage" },
            { id: "distributed", title: "Distributed / Ceph", desc: "RBD and OSDs" },
          ].map((item) => (
            <SelectionCard key={item.id} title={item.title} description={item.desc} onSelect={() => setAddKind(item.id)} />
          ))}
        </div>
      ) : null}
      {!firstRun && addKind && addKind !== "pick" ? (
        <div className="btn-row">
          <button className="btn btn-ghost" type="button" onClick={() => setAddKind("pick")}>
            Back
          </button>
        </div>
      ) : null}
      <div className="card-grid">
      {firstRun || addKind === "directory" ? (
        <article className="panel dashboard-card">
          <h2>{firstRun ? "First-run storage pool" : "Create Directory pool"}</h2>
          {firstRun ? (
            <p className="lede">
              This installation has no usable storage pool yet. Create a Directory pool. Images and disks
              can be stored now. Workloads need a usable pool before they can start.
            </p>
          ) : (
            <p className="lede">
              Add another Directory pool on a safe path. If the path shares the host root filesystem,
              a headroom warning is shown.
            </p>
          )}
          {mutate ? (
            <form
              className="form"
              onSubmit={(e) => {
                e.preventDefault();
                void onCreatePool();
              }}
            >
              <Field id="pool-name" label="Name" value={name} onChange={(e) => setName(e.target.value)} />
              <Field
                id="pool-path"
                label="Directory path"
                value={path}
                onChange={(e) => setPath(e.target.value)}
                hint="A safe default is /var/lib/ndl/storage/local. If this path shares the host root filesystem, a headroom warning is shown."
              />
              <button className="btn btn-primary" type="submit" disabled={busy}>
                Create Directory pool
              </button>
            </form>
          ) : (
            <p>An operator or administrator must create the first pool.</p>
          )}
        </article>
      ) : null}
      {addKind === "zfs" ? (
        <article className="panel dashboard-card">
          <h2>ZFS</h2>
          <p className="lede">
            Import by pool GUID or create on extra disks. The host root disk is refused. Incremental
            send is a ZFS capability. Directory incremental send stays no.
          </p>
          {zfs?.host_supported === false ? (
            <p className="banner banner-warn" role="status">
              {zfs.reason || "ZFS runtime install uses the Debian 13 adapter. Directory remains first-class."}
            </p>
          ) : null}
          {zfs?.status === "not_installed" ? (
            <p className="banner" role="status">
              ZFS userland is not installed. Directory storage remains the default. Optional package:{" "}
              {(zfs.packages ?? []).join(", ") || "zfsutils-linux"}.
            </p>
          ) : null}
          <form
            className="form"
            onSubmit={(e) => {
              e.preventDefault();
              void onImportZFS();
            }}
          >
            <Field id="zfs-name" label="Pool name" value={zfsName} onChange={(e) => setZfsName(e.target.value)} />
            <Field
              id="zfs-guid"
              label="zpool GUID"
              value={zfsGUID}
              onChange={(e) => setZfsGUID(e.target.value)}
              hint="Numeric pool GUID. Names are locators, not identity. Force import is refused."
            />
            <button className="btn btn-primary" type="submit" disabled={busy || !zfsGUID}>
              Import ZFS pool
            </button>
          </form>
          <form
            className="form"
            onSubmit={(e) => {
              e.preventDefault();
              void onCreateZFS();
            }}
          >
            <Field
              id="zfs-disk"
              label="Extra disk"
              value={zfsDisk}
              onChange={(e) => setZfsDisk(e.target.value)}
              hint="A by-id or extra-disk path such as /dev/disk/by-id/.... Not the host root disk."
            />
            <button className="btn" type="submit" disabled={busy || !zfsDisk}>
              Create ZFS pool
            </button>
          </form>
        </article>
      ) : null}
      {addKind === "lvm" ? (
        <article className="panel dashboard-card">
          <h2>LVM-thin</h2>
          <p className="lede">
            Create a volume group and thin pool on extra disks. The host root disk is refused.
            Incremental send is not an LVM capability. vgexport is refused.
          </p>
          {lvm?.host_supported === false ? (
            <p className="banner banner-warn" role="status">
              {lvm.reason || "LVM runtime install uses the Debian 13 adapter. Directory remains first-class."}
            </p>
          ) : null}
          {lvm?.status === "not_installed" ? (
            <p className="banner" role="status">
              LVM userland is not installed. Directory storage remains the default. Optional package:{" "}
              {(lvm.packages ?? []).join(", ") || "lvm2"}.
            </p>
          ) : null}
          <form
            className="form"
            onSubmit={(e) => {
              e.preventDefault();
              void onCreateLVM();
            }}
          >
            <Field id="lvm-name" label="Volume group name" value={lvmName} onChange={(e) => setLvmName(e.target.value)} />
            <Field
              id="lvm-disk"
              label="Extra disk"
              value={lvmDisk}
              onChange={(e) => setLvmDisk(e.target.value)}
              hint="A by-id or extra-disk path such as /dev/disk/by-id/.... Not the host root disk."
            />
            <button className="btn btn-primary" type="submit" disabled={busy || !lvmDisk}>
              Create LVM-thin pool
            </button>
          </form>
        </article>
      ) : null}
      {addKind === "network" ? (
        <article className="panel dashboard-card">
          <h2>Network storage</h2>
          <p className="lede">
            NFS and SMB are compute and library mounts. iSCSI is a raw LUN for one VM disk. If the
            share is down, volumes stay unavailable and are not deleted. Incremental send is not a
            network datastore capability. Backup destinations are configured on the Backups page.
          </p>
          {datastores?.host_supported === false ? (
            <p className="banner banner-warn" role="status">
              {datastores.reason || "Network datastore runtime uses the Debian 13 adapter."}
            </p>
          ) : null}
          {datastores?.status === "not_installed" ? (
            <p className="banner" role="status">
              Network datastore tools are optional. Directory remains the default. Optional packages:{" "}
              {(datastores.packages ?? []).join(", ") || "nfs-common, cifs-utils, open-iscsi"}.
            </p>
          ) : null}
          <form
            className="form"
            onSubmit={(e) => {
              e.preventDefault();
              void onCreateNFS();
            }}
          >
            <Field id="nfs-name" label="NFS pool name" value={nfsName} onChange={(e) => setNfsName(e.target.value)} />
            <Field
              id="nfs-locator"
              label="NFS locator"
              value={nfsLocator}
              onChange={(e) => setNfsLocator(e.target.value)}
              hint="server:/export. This is a locator, not identity. The pool UUID is identity."
            />
            <button className="btn btn-primary" type="submit" disabled={busy || !nfsLocator}>
              Add NFS share
            </button>
          </form>
          <form
            className="form"
            onSubmit={(e) => {
              e.preventDefault();
              void onCreateSMB();
            }}
          >
            <Field id="smb-name" label="SMB pool name" value={smbName} onChange={(e) => setSmbName(e.target.value)} />
            <Field
              id="smb-locator"
              label="SMB locator"
              value={smbLocator}
              onChange={(e) => setSmbLocator(e.target.value)}
              hint="//server/share. The password is written to a 0600 credentials file, never to argv or a unit file."
            />
            <Field id="smb-user" label="Username" value={smbUser} onChange={(e) => setSmbUser(e.target.value)} />
            <Field
              id="smb-pass"
              label="Password"
              type="password"
              autoComplete="new-password"
              value={smbPass}
              onChange={(e) => setSmbPass(e.target.value)}
            />
            <button className="btn" type="submit" disabled={busy || !smbLocator}>
              Add SMB share
            </button>
          </form>
          <form
            className="form"
            onSubmit={(e) => {
              e.preventDefault();
              void onCreateISCSI();
            }}
          >
            <Field id="iscsi-name" label="iSCSI pool name" value={iscsiName} onChange={(e) => setIscsiName(e.target.value)} />
            <Field
              id="iscsi-iqn"
              label="Target IQN"
              value={iscsiIQN}
              onChange={(e) => setIscsiIQN(e.target.value)}
              hint="iqn.yyyy-mm.domain:name. One VM disk LUN per pool. Snapshots are not available."
            />
            <Field
              id="iscsi-portal"
              label="Portal"
              value={iscsiPortal}
              onChange={(e) => setIscsiPortal(e.target.value)}
              hint="host:3260"
            />
            <button className="btn" type="submit" disabled={busy || !iscsiIQN || !iscsiPortal}>
              Add iSCSI target
            </button>
          </form>
        </article>
      ) : null}
      {addKind === "distributed" ? (
        <article className="panel dashboard-card">
          <h2>Distributed storage</h2>
          <p className="lede">
            Attach an external Ceph cluster and use an RBD as a VM disk. Enabling the feature does not start
            ceph-osd. OSD bring-up is a separate typed action on an extra disk. Keys stay in secrets.
          </p>
          {distributed?.host_supported === false ? (
            <p className="banner banner-warn" role="status">
              {distributed.reason || "Distributed storage runtime uses the Debian 13 adapter."}
            </p>
          ) : null}
          {distributed?.osd_started ? (
            <p className="banner" role="status">
              A ceph-osd process is running. Default install does not start OSDs.
            </p>
          ) : (
            <p className="banner" role="status">
              {distributed?.reason || "OSD bring-up is a typed action. Enabling distributed storage does not start ceph-osd."}
            </p>
          )}
          <form
            className="form"
            onSubmit={(e) => {
              e.preventDefault();
              void onAttachDistributed();
            }}
          >
            <Field id="dist-name" label="Pool name" value={distName} onChange={(e) => setDistName(e.target.value)} />
            <Field
              id="dist-locator"
              label="Monitor locator"
              value={distLocator}
              onChange={(e) => setDistLocator(e.target.value)}
              hint="mon[:port][,mon2[:port]]/pool. This is a locator, not identity."
            />
            <Field id="dist-user" label="Cephx user" value={distUser} onChange={(e) => setDistUser(e.target.value)} />
            <Field
              id="dist-key"
              label="Cephx key"
              type="password"
              value={distKey}
              onChange={(e) => setDistKey(e.target.value)}
              hint="Stored in secrets. Never returned in list JSON or placed in argv."
            />
            <button className="btn btn-primary" type="submit" disabled={busy || !distLocator || !distKey}>
              Attach distributed pool
            </button>
          </form>
          <form
            className="form"
            onSubmit={(e) => {
              e.preventDefault();
              void onCreateOSD();
            }}
          >
            <Field
              id="osd-disk"
              label="OSD extra disk"
              value={osdDisk}
              onChange={(e) => setOsdDisk(e.target.value)}
              hint="A by-id extra-disk path. The host root disk is refused. Sends X-Nodal-Confirm: start-ceph-osd."
            />
            <button className="btn" type="submit" disabled={busy || !osdDisk}>
              Bring up OSD
            </button>
          </form>
        </article>
      ) : null}
      </div>
      </Dialog>
      ) : null}
      <article className="panel table-card">
        <h2>Pools</h2>
        {loadState === "collecting" ? (
          <LoadingState label="Collecting" />
        ) : pools.length === 0 ? (
          <p className="muted">No storage pools.</p>
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Status</th>
                  <th>Backend</th>
                  <th>Physical total</th>
                  <th>Physical used</th>
                  <th>Physical available</th>
                  <th>Logical provisioned</th>
                  <th>Usage</th>
                  {mutate ? <th className="col-tools"><span className="visually-hidden">Actions</span></th> : null}
                </tr>
              </thead>
              <tbody>
                {pools.map((p) => (
                  <tr key={p.id} className={p.id === selected ? "is-selected" : undefined}>
                    <td>
                      <button className="linkish pool-name" type="button" onClick={() => setSelected(p.id)}>
                        {p.name}
                      </button>
                    </td>
                    <td>
                      <StatusBadge status={p.status} />
                    </td>
                    <td>{p.backend_type}</td>
                    <td>{capacityLabel(p.total_bytes, p.status)}</td>
                    <td>{capacityLabel(physicalUsedBytes(p), p.status)}</td>
                    <td>{capacityLabel(p.usable_bytes, p.status)}</td>
                    <td>{capacityLabel(p.provisioned_bytes, p.status)}</td>
                    <td>
                      <CapacityBar used={physicalUsedBytes(p)} total={p.total_bytes} />
                    </td>
                    {mutate ? (
                      <td className="col-tools">
                        <DeleteButton
                          path={`/storage/pools/${p.id}`}
                          name={p.name}
                          noun="pool"
                          label="Remove"
                          description={
                            <p>
                              No-dal stops managing this pool. Nothing on disk is deleted, formatted or unmounted. A
                              pool that still holds volumes or images cannot be removed.
                            </p>
                          }
                          onDeleted={() => {
                            const remaining = pools.filter((x) => x.id !== p.id);
                            setPools(remaining);
                            if (selected === p.id) {
                              setSelected(remaining[0]?.id ?? "");
                            }
                          }}
                        />
                      </td>
                    ) : null}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </article>
      {pool ? (
        <article className="panel">
          <h2>{pool.name}</h2>
          <dl className="definition-list">
            <div>
              <dt>Identity</dt>
              <dd>
                <code>{pool.id}</code>
              </dd>
            </div>
            <div>
              <dt>Locator</dt>
              <dd>
                <code>{pool.locator || "Not reported"}</code>
              </dd>
            </div>
            <div>
              <dt>Backend</dt>
              <dd>{pool.backend_type}</dd>
            </div>
            <div>
              <dt>Status</dt>
              <dd>{pool.status}</dd>
            </div>
            <div>
              <dt>Physical total</dt>
              <dd>{capacityLabel(pool.total_bytes, pool.status)}</dd>
            </div>
            <div>
              <dt>Physical used</dt>
              <dd>
                {capacityLabel(physicalUsedBytes(pool), pool.status)}
                <CapacityBar
                  used={physicalUsedBytes(pool)}
                  total={pool.total_bytes}
                  label="Physical consumption, not logical provisioned size"
                />
              </dd>
            </div>
            <div>
              <dt>Physical available</dt>
              <dd>{capacityLabel(pool.usable_bytes, pool.status)}</dd>
            </div>
            <div>
              <dt>Logical provisioned</dt>
              <dd>{capacityLabel(pool.provisioned_bytes, pool.status)}</dd>
            </div>
            <div>
              <dt>Volume allocated</dt>
              <dd>{capacityLabel(pool.allocated_bytes, pool.status)}</dd>
            </div>
            <div>
              <dt>Classes</dt>
              <dd>{(pool.storage_classes ?? []).join(", ")}</dd>
            </div>
            <div>
              <dt>Incremental send</dt>
              <dd>{pool.capabilities?.incremental_send ? "Yes" : "No"}</dd>
            </div>
            {pool.backend_type === "lvm" ? (
              <div>
                <dt>Thin pool metadata</dt>
                <dd>{pool.metadata_percent != null ? `${pool.metadata_percent.toFixed(1)}%` : "Not reported"}</dd>
              </div>
            ) : null}
          </dl>
          {/* The server sends its own over-provisioning warning; show ours only when it did not. */}
          {overcommitNote(pool) && !(pool.warning_text ?? []).some((t) => t.startsWith("Logical provisioned")) ? (
            <p className="banner banner-warn" role="status">
              {overcommitNote(pool)}
            </p>
          ) : null}
          {(pool.warning_text ?? []).map((text) => (
            <p key={text} className="banner banner-warn" role="status">
              {text}
            </p>
          ))}
          {pool.status === "unavailable" ? (
            <p className="banner banner-error" role="alert">
              This pool is unavailable. Stored objects were not deleted.
              {pool.reason ? ` ${pool.reason}` : ""}
            </p>
          ) : null}
        </article>
      ) : null}
      {pool && (volumeCreate || imageUpload) ? (
        <div className="pair-grid storage-forms">
          {volumeCreate ? (
          <article className="panel">
            <h2>Create volume</h2>
            <form
              className="form"
              onSubmit={(e) => {
                e.preventDefault();
                void onCreateVolume();
              }}
            >
              <label className="field">
                <span className="field-label">Class</span>
                <select className="field-input" value={volClass} onChange={(e) => setVolClass(e.target.value)}>
                  <option value="vm-disk">vm-disk</option>
                  <option value="container-root">container-root</option>
                  <option value="template">template</option>
                  <option value="backup-staging">backup-staging</option>
                </select>
              </label>
              <Field
                id="vol-size"
                label="Size (GiB)"
                type="number"
                min={1}
                value={volSizeGiB}
                onChange={(e) => setVolSizeGiB(e.target.value)}
              />
              <button className="btn btn-primary" type="submit" disabled={busy || pool.status === "unavailable"}>
                Create volume
              </button>
            </form>
          </article>
          ) : null}
          {imageUpload ? (
          <article className="panel">
            <h2>Upload image</h2>
            <form
              className="form"
              onSubmit={(e) => {
                e.preventDefault();
                void onUpload();
              }}
            >
              <label className="field">
                <span className="field-label">Kind</span>
                <select className="field-input" value={kind} onChange={(e) => setKind(e.target.value)}>
                  <option value="iso">ISO</option>
                  <option value="cloud-image">cloud-image</option>
                  <option value="disk-image">disk-image</option>
                </select>
              </label>
              <label className="field">
                <span className="field-label">File</span>
                <input
                  className="field-input"
                  type="file"
                  onChange={(e) => setFile(e.target.files?.[0] ?? null)}
                />
              </label>
              <button className="btn btn-primary" type="submit" disabled={busy || !file || pool.status === "unavailable"}>
                Upload
              </button>
            </form>
          </article>
          ) : null}
        </div>
      ) : null}
      <article className="panel storage-list">
        <h2>Volumes</h2>
        {volumes.length === 0 ? (
          <p className="muted">No volumes.</p>
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>UUID</th>
                  <th>Class</th>
                  <th>Status</th>
                  <th>Logical size</th>
                  <th>Physical allocated</th>
                  {volumeCreate ? <th className="col-tools"><span className="visually-hidden">Actions</span></th> : null}
                </tr>
              </thead>
              <tbody>
                {volumes.map((v) => (
                  <tr key={v.id}>
                    <td>
                      <code>{v.id}</code>
                    </td>
                    <td>{v.class}</td>
                    <td>
                      <StatusBadge status={v.status} />
                    </td>
                    <td>{capacityLabel(v.size_bytes, v.status)}</td>
                    <td>{capacityLabel(v.allocated_bytes, v.status)}</td>
                    {volumeCreate ? (
                      <td className="col-tools">
                        <DeleteButton
                          path={`/storage/volumes/${v.id}`}
                          name={v.id.slice(0, 8)}
                          noun="volume"
                          description={
                            <p>
                              The volume and its data are destroyed. Volumes attached to a workload or mounted into a
                              system container cannot be deleted. This cannot be undone.
                            </p>
                          }
                          onDeleted={() => setVolumes((cur) => cur.filter((x) => x.id !== v.id))}
                        />
                      </td>
                    ) : null}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </article>
      <article className="panel storage-list">
        <h2>Image library</h2>
        {images.length === 0 ? (
          <p className="muted">No library items.</p>
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>UUID</th>
                  <th>Name</th>
                  <th>Kind</th>
                  <th>Size</th>
                  <th>Checksum</th>
                  <th>Status</th>
                  {volumeCreate ? (
                    <th className="col-tools">
                      <span className="visually-hidden">Actions</span>
                    </th>
                  ) : null}
                </tr>
              </thead>
              <tbody>
                {images.map((item) => (
                  <tr key={item.id}>
                    <td>
                      <code>{item.id}</code>
                    </td>
                    <td>{item.display_name}</td>
                    <td>{item.kind}</td>
                    <td>{capacityLabel(item.size_bytes, item.status)}</td>
                    <td>
                      <code>{item.checksum_sha256.slice(0, 12)}</code>
                    </td>
                    <td>{item.status}</td>
                    {volumeCreate ? (
                      <td className="col-tools">
                        <DeleteButton
                          path={`/storage/images/${item.id}`}
                          name={item.display_name || item.id.slice(0, 8)}
                          noun="image"
                          description={
                            <p>
                              The image file is removed from the pool. Images attached to a VM as installation media or
                              used by a template cannot be deleted.
                            </p>
                          }
                          onDeleted={() => setImages((cur) => cur.filter((x) => x.id !== item.id))}
                        />
                      </td>
                    ) : null}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </article>
      <section className="storage-host" aria-label="Host disks">
        <div className="pair-grid">
        {!firstRun ? <HostDiskPanel mutate={mutate} /> : null}
        <article className="panel table-card">
          <h2>Host disks</h2>
          <p className="page-kicker">
            Physical devices on this host. This is not a storage pool. Unused disks can be assigned directly to a VM without
            formatting.
          </p>
          {hostDisks.length === 0 ? (
            <p className="muted">No whole disks reported.</p>
          ) : (
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Disk</th>
                    <th>Path</th>
                    <th>Capacity</th>
                    <th>Status</th>
                  </tr>
                </thead>
                <tbody>
                  {hostDisks.map((d) => (
                    <tr key={d.id}>
                      <td>
                        {d.display_name || d.model || d.id}
                        {d.existing_data ? " (existing data)" : ""}
                      </td>
                      <td>{d.by_id_path || d.id}</td>
                      <td>{d.size_bytes ? formatBytes(d.size_bytes) : "Not reported"}</td>
                      <td>
                        {d.assigned_workload_name
                          ? `Assigned directly to VM: ${d.assigned_workload_name}`
                          : d.eligible
                            ? "Available physical device"
                            : (d.reasons ?? []).join("; ") || "Unavailable"}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </article>
        </div>
      </section>
      {!firstRun ? (
        <div id="manage" className="storage-manage">
          <SectionScopeProvider>
            <StorageManagePage />
          </SectionScopeProvider>
        </div>
      ) : null}
      {!firstRun ? <R2BucketsPanel mutate={hasGrant(user, "cloudflare.manage")} /> : null}
    </section>
  );
}
