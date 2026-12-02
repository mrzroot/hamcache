import React, { useEffect, useState } from "react";
import {
  Activity,
  Box,
  CheckCircle2,
  Database,
  HardDrive,
  KeyRound,
  Languages,
  RefreshCw,
  ShieldCheck,
  Terminal,
  Trash2,
  WifiOff,
} from "lucide-react";
import { dict, Lang } from "./i18n";

interface Stats {
  total_artifacts: number;
  total_bytes: number;
  quota_bytes: number;
  total_requests: number;
  cache_hits: number;
  cache_misses: number;
  failed_requests: number;
  hit_ratio: number;
  bytes_saved: number;
  avg_latency_ms: number;
}

interface Artifact {
  key: string;
  ecosystem: string;
  name: string;
  version: string;
  sha256: string;
  size_bytes: number;
  hit_count: number;
}

interface ReqLog {
  id: number;
  ecosystem: string;
  method: string;
  path: string;
  status_code: number;
  cache_hit: boolean;
  bytes_sent: number;
  latency_ms: number;
}

interface TokenRec {
  id: number;
  name: string;
  prefix: string;
  created_at: string;
}

const DEMO_STATS: Stats = {
  total_artifacts: 148,
  total_bytes: 184_549_376,
  quota_bytes: 2_147_483_648,
  total_requests: 620,
  cache_hits: 549,
  cache_misses: 71,
  failed_requests: 0,
  hit_ratio: 0.885,
  bytes_saved: 1_280_000_000,
  avg_latency_ms: 3.4,
};

const DEMO_ARTIFACTS: Artifact[] = [
  { key: "npm:react/-/react-19.0.0.tgz", ecosystem: "npm", name: "react", version: "19.0.0", sha256: "8f4e2a91c0d1b87f4a21", size_bytes: 245760, hit_count: 19 },
  { key: "pypi:packages/pydantic-2.10.0-py3-none-any.whl", ecosystem: "pypi", name: "pydantic", version: "2.10.0", sha256: "3d91c77f1289b0e4a120", size_bytes: 468992, hit_count: 14 },
  { key: "docker:sha256:44cf07d57ee4", ecosystem: "docker", name: "library/node", version: "22-alpine", sha256: "44cf07d57ee498e120ab", size_bytes: 49283072, hit_count: 6 },
];

const DEMO_REQUESTS: ReqLog[] = [
  { id: 101, ecosystem: "npm", method: "GET", path: "/npm/react/-/react-19.0.0.tgz", status_code: 200, cache_hit: true, bytes_sent: 245760, latency_ms: 2 },
  { id: 100, ecosystem: "pypi", method: "GET", path: "/pypi/packages/pydantic-2.10.0-py3-none-any.whl", status_code: 200, cache_hit: true, bytes_sent: 468992, latency_ms: 3 },
  { id: 99, ecosystem: "docker", method: "GET", path: "/v2/library/node/blobs/sha256:44cf07d57ee4", status_code: 200, cache_hit: false, bytes_sent: 49283072, latency_ms: 412 },
];

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  if (n < 1024 * 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(1)} MB`;
  return `${(n / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

function HamcacheLogo() {
  return (
    <svg width="34" height="34" viewBox="0 0 36 36" fill="none" aria-hidden="true">
      <polygon points="18,2 32,10 32,26 18,34 4,26 4,10" stroke="#10b981" strokeWidth="2.2" fill="#0c1829" />
      <circle cx="18" cy="18" r="5" fill="#f59e0b" />
      <line x1="18" y1="6" x2="18" y2="13" stroke="#38bdf8" strokeWidth="1.8" />
      <line x1="8" y1="24" x2="13.5" y2="20.5" stroke="#38bdf8" strokeWidth="1.8" />
      <line x1="28" y1="24" x2="22.5" y2="20.5" stroke="#38bdf8" strokeWidth="1.8" />
    </svg>
  );
}

export function App() {
  const [lang, setLang] = useState<Lang>(() => {
    const q = new URLSearchParams(window.location.search).get("lang");
    if (q === "fa" || q === "en") return q;
    const saved = localStorage.getItem("hamcache_lang");
    if (saved === "fa" || saved === "en") return saved;
    return /^fa/i.test(navigator.language || "") ? "fa" : "en";
  });
  const [theme, setTheme] = useState<"auto" | "light" | "dark">(() => {
    const th = localStorage.getItem("hamcache_theme");
    return th === "light" || th === "dark" || th === "auto" ? th : "auto";
  });
  const [view, setView] = useState<"intro" | "app">("intro");
  const [simMode, setSimMode] = useState<"hit" | "miss" | "offline">("hit");

  const [online, setOnline] = useState(false);
  const [stats, setStats] = useState<Stats>(DEMO_STATS);
  const [artifacts, setArtifacts] = useState<Artifact[]>(DEMO_ARTIFACTS);
  const [requests, setRequests] = useState<ReqLog[]>(DEMO_REQUESTS);
  const [tokens, setTokens] = useState<TokenRec[]>([]);
  const [newTokenName, setNewTokenName] = useState("");
  const [createdToken, setCreatedToken] = useState("");

  const t = dict[lang];

  useEffect(() => {
    document.documentElement.lang = lang;
    document.documentElement.dir = lang === "fa" ? "rtl" : "ltr";
    localStorage.setItem("hamcache_lang", lang);
  }, [lang]);

  useEffect(() => {
    document.documentElement.setAttribute("data-theme", theme);
    localStorage.setItem("hamcache_theme", theme);
  }, [theme]);

  const loadDaemon = async () => {
    try {
      const h = await fetch("/api/health");
      if (!h.ok) throw new Error("offline");
      setOnline(true);
      const [sRes, aRes, rRes, tRes] = await Promise.all([
        fetch("/api/stats"),
        fetch("/api/artifacts"),
        fetch("/api/requests"),
        fetch("/api/tokens"),
      ]);
      if (sRes.ok) setStats(await sRes.json());
      if (aRes.ok) setArtifacts((await aRes.json()).artifacts || []);
      if (rRes.ok) setRequests((await rRes.json()).requests || []);
      if (tRes.ok) setTokens((await tRes.json()).tokens || []);
    } catch {
      setOnline(false);
    }
  };

  useEffect(() => {
    loadDaemon();
  }, [view]);

  const handleCreateToken = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newTokenName.trim() || !online) return;
    const res = await fetch("/api/tokens", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name: newTokenName.trim() }),
    });
    if (res.ok) {
      const data = await res.json();
      setCreatedToken(data.token);
      setNewTokenName("");
      loadDaemon();
    }
  };

  const handleRevokeToken = async (id: number) => {
    if (!online) return;
    await fetch(`/api/tokens?id=${id}`, { method: "DELETE" });
    loadDaemon();
  };

  const handleClean = async () => {
    if (!online) return;
    await fetch("/api/cache/clean", { method: "POST" });
    loadDaemon();
  };

  return (
    <div className="hc-shell">
      <nav className="hc-nav">
        <div className="hc-brand">
          <HamcacheLogo />
          <div>
            <div>{t.brand}</div>
            <div style={{ fontSize: "0.75rem", color: "var(--muted)", fontWeight: 400 }}>{t.tagline}</div>
          </div>
        </div>
        <div className="hc-nav-actions">
          <button className={`btn ${view === "intro" ? "btn-primary" : ""}`} onClick={() => setView("intro")}>
            <Box size={16} /> {t.navIntro}
          </button>
          <button className={`btn ${view === "app" ? "btn-primary" : ""}`} onClick={() => setView("app")}>
            <Activity size={16} /> {t.navApp}
          </button>
          <a className="btn" href="https://github.com/mrzroot/hamcache" target="_blank" rel="noreferrer">
            GitHub
          </a>
          <button className="btn" onClick={() => setTheme(theme === "auto" ? "dark" : theme === "dark" ? "light" : "auto")} aria-label="Toggle theme">
            {theme}
          </button>
          <button className="btn" dir="auto" onClick={() => setLang(lang === "fa" ? "en" : "fa")} aria-label="Toggle language">
            <Languages size={16} /> <bdi dir="auto">{lang === "fa" ? "English" : "فارسی"}</bdi>
          </button>
        </div>
      </nav>

      {view === "intro" ? (
        <>
          <section className="hc-hero">
            <div>
              <span className="badge">
                <ShieldCheck size={15} /> {t.heroBadge}
              </span>
              <h1>{t.heroTitle}</h1>
              <p>{t.heroDesc}</p>
              <div style={{ display: "flex", flexWrap: "wrap", gap: "12px" }}>
                <button className="btn btn-primary" onClick={() => setView("app")}>
                  <Activity size={17} /> {t.openDashboard}
                </button>
                <a className="btn btn-amber" href="#quickstart">
                  <Terminal size={17} /> {t.runCli}
                </a>
              </div>
            </div>

            <div className="card topo-box">
              <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
                <strong style={{ fontSize: "0.95rem" }}>{t.simTitle}</strong>
                <span className="tag mono">127.0.0.1:4873</span>
              </div>

              <div style={{ display: "flex", flexWrap: "wrap", gap: 8, marginBottom: 14 }}>
                <button className={`btn ${simMode === "hit" ? "btn-primary" : ""}`} onClick={() => setSimMode("hit")}>
                  {t.simModeHit}
                </button>
                <button className={`btn ${simMode === "miss" ? "btn-amber" : ""}`} onClick={() => setSimMode("miss")}>
                  {t.simModeMiss}
                </button>
                <button className={`btn ${simMode === "offline" ? "btn-primary" : ""}`} onClick={() => setSimMode("offline")}>
                  {t.simModeOffline}
                </button>
              </div>

              <svg viewBox="0 0 560 220" width="100%" aria-label="HAMCACHE Network Topology">
                <rect x="14" y="24" width="128" height="54" rx="10" fill="#0f1b2e" stroke="#38bdf8" />
                <text x="78" y="48" textAnchor="middle" fill="#e6eef9" fontSize="12" fontWeight="600">Dev Workstation</text>
                <text x="78" y="65" textAnchor="middle" fill="#8fa3bf" fontSize="10">npm / pip / docker</text>

                <rect x="14" y="138" width="128" height="54" rx="10" fill="#0f1b2e" stroke="#38bdf8" />
                <text x="78" y="162" textAnchor="middle" fill="#e6eef9" fontSize="12" fontWeight="600">Team CI Runner</text>
                <text x="78" y="179" textAnchor="middle" fill="#8fa3bf" fontSize="10">LAN Token Auth</text>

                <rect x="210" y="62" width="146" height="96" rx="12" fill="#0d2324" stroke="#10b981" strokeWidth="2" />
                <text x="283" y="96" textAnchor="middle" fill="#6ee7b7" fontSize="13" fontWeight="700">HAMCACHE</text>
                <text x="283" y="116" textAnchor="middle" fill="#e6eef9" fontSize="10">Gateway + SQLite</text>
                <text x="283" y="134" textAnchor="middle" fill="#f59e0b" fontSize="10">
                  {simMode === "offline" ? ".hcb Verified Store" : "SHA-256 Blob CAS"}
                </text>

                <rect x="418" y="68" width="128" height="84" rx="10" fill="#131926" stroke={simMode === "miss" ? "#f59e0b" : "#334155"} strokeDasharray={simMode === "offline" ? "4 4" : undefined} />
                <text x="482" y="102" textAnchor="middle" fill={simMode === "offline" ? "#64748b" : "#e6eef9"} fontSize="12" fontWeight="600">
                  {simMode === "offline" ? "Air-Gapped" : "Upstreams"}
                </text>
                <text x="482" y="122" textAnchor="middle" fill="#8fa3bf" fontSize="10">
                  {simMode === "offline" ? "No Internet Needed" : "npmjs / pypi / v2"}
                </text>

                <line x1="142" y1="52" x2="210" y2="96" stroke="#10b981" strokeWidth="2.5" className="pulse-line" />
                <line x1="142" y1="165" x2="210" y2="128" stroke="#38bdf8" strokeWidth="2.5" className="pulse-line" />
                {simMode === "miss" && (
                  <line x1="356" y1="110" x2="418" y2="110" stroke="#f59e0b" strokeWidth="2.5" className="pulse-line" />
                )}
              </svg>

              <p style={{ margin: "10px 0 0", fontSize: "0.88rem", color: "var(--muted)" }}>
                {simMode === "hit" ? t.simDescHit : simMode === "miss" ? t.simDescMiss : t.simDescOffline}
              </p>
            </div>
          </section>

          <section className="grid-2" style={{ marginBottom: 26 }}>
            <div className="card">
              <h3 style={{ marginTop: 0, color: "#fca5a5" }}>{t.probTitle}</h3>
              <ul>
                {t.probList.map((item) => (
                  <li key={item} style={{ marginBottom: 8 }}>{item}</li>
                ))}
              </ul>
            </div>
            <div className="card">
              <h3 style={{ marginTop: 0, color: "#6ee7b7" }}>{t.solTitle}</h3>
              <ul>
                {t.solList.map((item) => (
                  <li key={item} style={{ marginBottom: 8 }}>{item}</li>
                ))}
              </ul>
            </div>
          </section>

          <section style={{ marginBottom: 30 }}>
            <h2>{t.archTitle}</h2>
            <div className="grid-4">
              {t.modules.map((m) => (
                <div className="card" key={m.title}>
                  <h4 style={{ marginTop: 0, color: "var(--cyan)" }}>{m.title}</h4>
                  <p style={{ margin: 0, fontSize: "0.88rem", color: "var(--muted)" }}>{m.desc}</p>
                </div>
              ))}
            </div>
          </section>

          <section id="quickstart" className="card">
            <h2 style={{ marginTop: 0 }}>{t.installTitle}</h2>
            <pre className="code-block">
{`# 1. Start the local HAMCACHE daemon (localhost:4873)
hamcache start --quota-mb 4096

# 2. Point npm or pip to HAMCACHE
npm config set registry http://127.0.0.1:4873/npm/
pip install --index-url http://127.0.0.1:4873/pypi/simple/ fastapi

# 3. Create & verify a portable offline bundle (.hcb)
hamcache prefetch ./package-lock.json
hamcache bundle create ./my-project -o my-project.hcb
hamcache bundle verify ./my-project.hcb
hamcache bundle restore ./my-project.hcb`}
            </pre>
          </section>
        </>
      ) : (
        <main style={{ paddingTop: 26 }}>
          <div style={{ display: "flex", flexWrap: "wrap", justifyContent: "space-between", alignItems: "center", gap: 12, marginBottom: 18 }}>
            <div>
              <h1 style={{ margin: 0, fontSize: "1.6rem" }}>{t.dashTitle}</h1>
              <div style={{ display: "flex", alignItems: "center", gap: 8, marginTop: 6, fontSize: "0.88rem", color: online ? "#6ee7b7" : "#fcd34d" }}>
                {online ? <CheckCircle2 size={16} /> : <WifiOff size={16} />}
                <span>{online ? t.dashOnline : t.dashOffline}</span>
              </div>
            </div>
            <div style={{ display: "flex", gap: 10 }}>
              <button className="btn" onClick={loadDaemon}>
                <RefreshCw size={15} /> {t.refresh}
              </button>
              <button className="btn btn-danger" onClick={handleClean} disabled={!online}>
                <Trash2 size={15} /> {t.cleanCache}
              </button>
            </div>
          </div>

          <section className="grid-4" style={{ marginBottom: 22 }}>
            <div className="card">
              <div style={{ color: "var(--muted)", fontSize: "0.84rem", display: "flex", alignItems: "center", gap: 6 }}>
                <Database size={15} /> {t.kpiArtifacts}
              </div>
              <div className="kpi-val">{stats.total_artifacts}</div>
            </div>
            <div className="card">
              <div style={{ color: "var(--muted)", fontSize: "0.84rem", display: "flex", alignItems: "center", gap: 6 }}>
                <HardDrive size={15} /> {t.kpiSize}
              </div>
              <div className="kpi-val">{formatBytes(stats.total_bytes)} / {formatBytes(stats.quota_bytes)}</div>
            </div>
            <div className="card">
              <div style={{ color: "var(--muted)", fontSize: "0.84rem", display: "flex", alignItems: "center", gap: 6 }}>
                <Activity size={15} /> {t.kpiHitRatio}
              </div>
              <div className="kpi-val" style={{ color: "var(--emerald)" }}>{(stats.hit_ratio * 100).toFixed(1)}%</div>
            </div>
            <div className="card">
              <div style={{ color: "var(--muted)", fontSize: "0.84rem" }}>{t.kpiSaved}</div>
              <div className="kpi-val" style={{ color: "var(--amber)" }}>{formatBytes(stats.bytes_saved)}</div>
            </div>
          </section>

          <section className="card" style={{ marginBottom: 22 }}>
            <h3 style={{ marginTop: 0, display: "flex", alignItems: "center", gap: 8 }}>
              <KeyRound size={17} /> {t.tokensTitle}
            </h3>
            <form onSubmit={handleCreateToken} style={{ display: "flex", flexWrap: "wrap", gap: 10, marginBottom: 12 }}>
              <input
                value={newTokenName}
                onChange={(e) => setNewTokenName(e.target.value)}
                placeholder={t.tokenPlaceholder}
                style={{ flex: 1, minWidth: 220, padding: "8px 12px", borderRadius: 8, border: "1px solid var(--border)", background: "var(--bg)", color: "var(--text)", fontFamily: "inherit" }}
              />
              <button className="btn btn-primary" type="submit" disabled={!online}>
                {t.createToken}
              </button>
            </form>
            {createdToken && (
              <pre className="code-block" style={{ marginBottom: 12 }}>{createdToken}</pre>
            )}
            {tokens.length > 0 && (
              <div style={{ display: "flex", flexWrap: "wrap", gap: 8 }}>
                {tokens.map((tk) => (
                  <span key={tk.id} className="tag" style={{ display: "inline-flex", alignItems: "center", gap: 8 }}>
                    <strong>{tk.name}</strong> <span className="mono">{tk.prefix}</span>
                    <button className="btn btn-danger" style={{ padding: "2px 8px", fontSize: "0.75rem" }} onClick={() => handleRevokeToken(tk.id)}>
                      {t.revoke}
                    </button>
                  </span>
                ))}
              </div>
            )}
          </section>

          <section className="grid-2">
            <div>
              <h3>{t.artifactsTitle}</h3>
              <div className="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>{t.colEcosystem}</th>
                      <th>{t.colPackage}</th>
                      <th>{t.colSize}</th>
                      <th>{t.colHits}</th>
                      <th>{t.colHash}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {artifacts.map((a) => (
                      <tr key={a.key}>
                        <td><span className="tag">{a.ecosystem}</span></td>
                        <td className="mono">{a.name}@{a.version || "blob"}</td>
                        <td>{formatBytes(a.size_bytes)}</td>
                        <td>{a.hit_count}</td>
                        <td className="mono">{a.sha256.slice(0, 12)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>

            <div>
              <h3>{t.requestsTitle}</h3>
              <div className="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>{t.colEcosystem}</th>
                      <th>Path</th>
                      <th>{t.colStatus}</th>
                      <th>{t.colLatency}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {requests.map((r) => (
                      <tr key={r.id}>
                        <td><span className="tag">{r.ecosystem}</span></td>
                        <td className="mono">{r.path}</td>
                        <td>
                          <span className={`tag ${r.cache_hit ? "tag-hit" : "tag-miss"}`}>
                            {r.cache_hit ? "HIT" : "MISS"} ({r.status_code})
                          </span>
                        </td>
                        <td className="mono">{r.latency_ms} ms</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          </section>
        </main>
      )}
    </div>
  );
}
