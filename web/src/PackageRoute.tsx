import { useState } from "react";
import { Archive, Box, CloudDownload, Database, Play, Terminal } from "lucide-react";
import { dict, type Lang } from "./i18n";
import type { SimScenario } from "./BunkerCanvas";

const artifacts = { npm: "react-19.0.0.tgz", PyPI: "pydantic-2.10.0.whl", "Docker V2": "node:22-alpine" };
type Ecosystem = keyof typeof artifacts;

const modes: SimScenario[] = ["hit", "miss", "offline"];

interface Props {
  lang: Lang;
  onScenarioChange?: (mode: SimScenario, run: number) => void;
}

export function PackageRoute({ lang, onScenarioChange }: Props) {
  const t = dict[lang];
  const fa = lang === "fa";
  const [mode, setMode] = useState<SimScenario>("hit");
  const [ecosystem, setEcosystem] = useState<Ecosystem>("npm");
  const [run, setRun] = useState(0);

  const modeLabels = {
    hit: fa ? "اصابت کش" : "Cache hit",
    miss: fa ? "دریافت اولیه" : "First fetch",
    offline: fa ? "بازیابی آفلاین" : "Offline restore",
  };

  const client = { Icon: Terminal, name: fa ? "محیط ساخت" : "Build client", detail: ecosystem };
  const cache = { Icon: Database, name: fa ? "انبار هم‌کش" : "HAMCACHE store", detail: "SHA-256 + SQLite" };
  const upstream = { Icon: CloudDownload, name: fa ? "رجیستری مبدأ" : "Upstream registry", detail: ecosystem };
  const archive = { Icon: Archive, name: fa ? "بستهٔ تأییدشده" : "Verified bundle", detail: ".hcb" };
  const routes = { hit: [cache, client], miss: [upstream, cache, client], offline: [archive, cache, client] };
  const description = { hit: t.simDescHit, miss: t.simDescMiss, offline: t.simDescOffline };

  const trigger = (nextMode: SimScenario) => {
    const nextRun = run + 1;
    setMode(nextMode);
    setRun(nextRun);
    onScenarioChange?.(nextMode, nextRun);
  };

  return (
    <section className="package-route" aria-labelledby="package-route-title">
      <header className="package-header">
        <div>
          <p>{fa ? "شبیه‌سازی مسیر بسته" : "Package route simulation"}</p>
          <h2 id="package-route-title">{fa ? "بسته از کجا می‌رسد؟" : "Where does the package come from?"}</h2>
        </div>
        <bdi className="package-address mono" dir="ltr">127.0.0.1:4873</bdi>
      </header>
      <div className="package-controls">
        <div className="package-modes" role="group" aria-label={fa ? "مسیر دریافت بسته" : "Artifact delivery scenario"}>
          {modes.map((next) => (
            <button key={next} type="button" className="btn" aria-pressed={mode === next}
              onClick={() => trigger(next)}>{modeLabels[next]}</button>
          ))}
        </div>
        <label className="package-select">
          <span>{fa ? "رجیستری" : "Registry"}</span>
          <select value={ecosystem} onChange={(event) => {
            setEcosystem(event.target.value as Ecosystem);
            const nextRun = run + 1;
            setRun(nextRun);
            onScenarioChange?.(mode, nextRun);
          }}>
            {Object.keys(artifacts).map((name) => <option key={name}>{name}</option>)}
          </select>
        </label>
      </div>
      <div className="package-artifact"><Box size={17} aria-hidden="true" /><bdi className="mono" dir="ltr">{artifacts[ecosystem]}</bdi></div>
      <ol key={run} className="package-stages" data-play={run > 0}>
        {routes[mode].map(({ Icon, name, detail }) => (
          <li key={name} className="package-stop">
            <Icon size={23} aria-hidden="true" />
            <strong>{name}</strong>
            <bdi className="mono" dir="ltr">{detail}</bdi>
          </li>
        ))}
      </ol>
      <div className="package-notes">
        <p aria-live="polite">{description[mode]}</p>
        <button type="button" className="btn" onClick={() => trigger(mode)}>
          <Play size={14} aria-hidden="true" /> {fa ? "پخش دوباره" : "Replay route"}
        </button>
      </div>
    </section>
  );
}
