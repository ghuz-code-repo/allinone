import { useEffect, useState } from "react";
import { api, type MyHouse as House } from "../lib/api";
import { t, type Lang } from "../lib/i18n";
import { RichText } from "../components/common";
import { MediaGallery } from "../components/Media";

// MyHouse: what the management company tells residents about each of their houses.
export function MyHouse({ lang, onBack }: { lang: Lang; onBack: () => void }) {
  const [houses, setHouses] = useState<House[] | null>(null);
  const [current, setCurrent] = useState(0);
  const [error, setError] = useState("");
  useEffect(() => {
    api<House[]>("res", "/resident/houses").then((l) => setHouses(l ?? [])).catch((e) => setError(e.message));
  }, []);

  const house = houses?.find((h) => h.id === current) ?? houses?.[0];
  return (
    <div className="page">
      <button className="small secondary" onClick={onBack}>← {t(lang, "back")}</button>
      <h1>{t(lang, "myHouse")}</h1>
      {error && <p className="error">{error}</p>}
      {!houses && !error && <p>{t(lang, "loading")}</p>}
      {houses?.length === 0 && <div className="notice">{t(lang, "myHouseNoVerified")}</div>}

      {houses && houses.length > 1 && (
        <div className="tabs house-tabs" role="tablist">
          {houses.map((h) => (
            <button key={h.id} role="tab" aria-selected={h.id === house?.id} className={h.id === house?.id ? "on" : ""}
              onClick={() => setCurrent(h.id)}>
              {h.name}
            </button>
          ))}
        </div>
      )}

      {house && (
        <>
          {houses!.length === 1 && <h2 style={{ marginTop: 4 }}>{house.name}</h2>}
          {house.address && <p className="house-address">📍 {house.address}</p>}
          {house.sections.length === 0 && <p className="hint">{t(lang, "myHouseEmpty")}</p>}
          {house.sections.map((s, i) => (
            <details key={s.id} className="card house-section" open={i < 2}>
              <summary>
                <span className="house-icon" aria-hidden>{s.icon}</span>
                <b className="spacer">{lang === "uz" ? s.titleUz : s.titleRu}</b>
                <span className="chev" aria-hidden>▶</span>
              </summary>
              <RichText text={lang === "uz" ? s.bodyUz || s.bodyRu : s.bodyRu || s.bodyUz} />
              <MediaGallery area="res" items={s.media} lang={lang} />
            </details>
          ))}
        </>
      )}
    </div>
  );
}
