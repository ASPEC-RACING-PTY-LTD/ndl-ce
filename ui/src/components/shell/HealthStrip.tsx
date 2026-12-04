import { useEffect, useRef, useState } from "react";
import { TONE_LABEL, useControlPlane, useHostScope, useServiceScopes, useWorkloadScope, worst, type ScopeHealth } from "../../health/model";
import { Link } from "../Link";

/**
 * HealthStrip is the header's status line. Each scope it watches (host,
 * control plane, workloads, services) has its own indicator, so a fault in
 * one never hides behind an all-clear in another.
 */
export function HealthStrip() {
  const host = useHostScope();
  const control = useControlPlane(15000);
  const workloads = useWorkloadScope(30000);
  const { services } = useServiceScopes();
  const scopes = [host, control, workloads.value ? workloads : null].filter((s): s is ScopeHealth => Boolean(s));
  return (
    <div className="health-strip" role="group" aria-label="System health">
      {scopes.map((s) => (
        <Link key={s.id} href={s.href} className={`health-item is-${s.tone}`} title={`${s.label}: ${TONE_LABEL[s.tone]}. ${s.detail}`}>
          <span className="health-pip" aria-hidden="true" />
          <span className="health-label">{s.label}</span>
          <span className="health-value">{s.value}</span>
        </Link>
      ))}
      {services.length ? <ServicesItem services={services} /> : null}
    </div>
  );
}

function ServicesItem({ services }: { services: ScopeHealth[] }) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const tone = worst(services.map((s) => s.tone));
  const troubled = services.filter((s) => s.tone === "bad" || s.tone === "warn").length;

  useEffect(() => {
    if (!open) {
      return;
    }
    function onDoc(e: MouseEvent) {
      if (root.current && !root.current.contains(e.target as Node)) {
        setOpen(false);
      }
    }
    function onKey(e: KeyboardEvent) {
      if (e.key === "Escape") {
        setOpen(false);
      }
    }
    document.addEventListener("mousedown", onDoc);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDoc);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  return (
    <div className="menu health-services" ref={root}>
      <button
        type="button"
        className={`health-item is-${tone}`}
        aria-haspopup="dialog"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        title={`Services: ${troubled ? `${troubled} need attention` : TONE_LABEL[tone]}`}
      >
        <span className="health-pip" aria-hidden="true" />
        <span className="health-label">Services</span>
        <span className="health-value">{troubled ? `${troubled} of ${services.length} need attention` : `${services.length} OK`}</span>
      </button>
      {open ? (
        <div className="menu-panel health-panel" role="dialog" aria-label="Service health">
          <table className="health-table">
            <tbody>
              {services.map((s) => (
                <tr key={s.id} className={`is-${s.tone}`}>
                  <td>
                    <span className="health-pip" aria-hidden="true" />
                    <Link href={s.href} onClick={() => setOpen(false)}>
                      {s.label}
                    </Link>
                  </td>
                  <td className="num">{s.value}</td>
                  <td className="muted">{s.detail}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : null}
    </div>
  );
}
