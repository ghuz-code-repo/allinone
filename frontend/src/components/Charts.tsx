import { useState } from "react";

// Two-series grouped bars over time (accepted / done). Colours: validated categorical slots 1–2 (blue, orange);
// orange sits below 3:1 on white, so the chart always has a legend, a hover tooltip and a table view.
export function PairBars({ data, aLabel, bLabel, caption }: {
  data: { label: string; title: string; a: number; b: number }[];
  aLabel: string;
  bLabel: string;
  caption: string;
}) {
  const [hover, setHover] = useState<number | null>(null);
  const [table, setTable] = useState(false);
  const max = Math.max(1, ...data.flatMap((d) => [d.a, d.b]));
  const top = niceMax(max);
  const H = 160;
  const groupW = 100 / Math.max(1, data.length);
  return (
    <figure className="viz">
      <figcaption className="viz-head">
        <b>{caption}</b>
        <span className="viz-legend">
          <span><i className="sw s1" />{aLabel}</span>
          <span><i className="sw s2" />{bLabel}</span>
        </span>
        <button className="small secondary" onClick={() => setTable(!table)}>{table ? "График" : "Таблица"}</button>
      </figcaption>
      {table ? (
        <table className="viz-table">
          <thead><tr><th>Период</th><th>{aLabel}</th><th>{bLabel}</th></tr></thead>
          <tbody>{data.map((d) => <tr key={d.label}><td>{d.title}</td><td>{d.a}</td><td>{d.b}</td></tr>)}</tbody>
        </table>
      ) : (
        <div className="viz-plot" style={{ height: H + 22 }} onMouseLeave={() => setHover(null)}>
          <div className="viz-grid" style={{ height: H }}>
            {[top, top / 2, 0].map((v) => <div key={v} className="viz-gridline"><span>{v}</span></div>)}
          </div>
          <div className="viz-bars" style={{ height: H }}>
            {data.map((d, i) => (
              <div key={d.label} className={`viz-group ${hover === i ? "hover" : ""}`} style={{ width: `${groupW}%` }}
                onMouseEnter={() => setHover(i)} onFocus={() => setHover(i)} tabIndex={0}
                aria-label={`${d.title}: ${aLabel} ${d.a}, ${bLabel} ${d.b}`}>
                <div className="viz-bar s1" style={{ height: `${(d.a / top) * 100}%` }} />
                <div className="viz-bar s2" style={{ height: `${(d.b / top) * 100}%` }} />
                {hover === i && (
                  <div className={`viz-tip ${i > data.length / 2 ? "left" : ""}`} role="tooltip">
                    <b>{d.title}</b>
                    <div><i className="sw s1" />{aLabel}: <b>{d.a}</b></div>
                    <div><i className="sw s2" />{bLabel}: <b>{d.b}</b></div>
                  </div>
                )}
              </div>
            ))}
          </div>
          <div className="viz-axis">
            {data.map((d, i) => (
              <span key={d.label} style={{ width: `${groupW}%` }}>
                {/* label every other tick when crowded */}
                {data.length <= 8 || i % 2 === data.length % 2 ? d.label : ""}
              </span>
            ))}
          </div>
        </div>
      )}
    </figure>
  );
}

// Single-series horizontal bars with the value printed: no legend needed, the title names the measure.
export function HBars({ items, caption, onClick }: {
  items: { name: string; value: number; hint?: string }[];
  caption: string;
  onClick?: (name: string) => void;
}) {
  const max = Math.max(1, ...items.map((x) => x.value));
  return (
    <figure className="viz">
      <figcaption className="viz-head"><b>{caption}</b></figcaption>
      {items.length === 0 && <p className="hint">Нет данных за период</p>}
      <div className="hbars">
        {items.map((x) => (
          <div key={x.name} className={`hbar ${onClick ? "clickable" : ""}`} onClick={onClick ? () => onClick(x.name) : undefined}
            title={x.hint}>
            <span className="hbar-name">{x.name}</span>
            <span className="hbar-track"><span className="hbar-fill" style={{ width: `${(x.value / max) * 100}%` }} /></span>
            <b className="hbar-val">{x.value}</b>
          </div>
        ))}
      </div>
    </figure>
  );
}

function niceMax(v: number) {
  if (v <= 4) return 4;
  const p = 10 ** Math.floor(Math.log10(v));
  for (const m of [1, 2, 2.5, 5, 10]) if (m * p >= v) return Math.ceil((m * p) / 2) * 2;
  return v;
}
