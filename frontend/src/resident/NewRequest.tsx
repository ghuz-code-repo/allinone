import { useEffect, useState } from "react";
import { api, type CatalogNode, type Incident, type Request } from "../lib/api";
import { nodeTitle, pick, t, type Lang } from "../lib/i18n";
import { fmtDateTime, premiseLabel, priceLabel } from "../lib/format";
import { haptic } from "../lib/telegram";
import { GuardButton, useAction } from "../components/common";
import { PhotoPicker } from "../components/PhotoPicker";
import type { Premise, PublicPrice } from "./ResidentApp";
import { IncidentNotice } from "./IncidentNotice";

// pathTo finds the chain of catalog nodes from a root to the node with the given id.
function pathTo(nodes: CatalogNode[], id: number): CatalogNode[] | null {
  for (const n of nodes) {
    if (n.id === id) return [n];
    const sub = pathTo(n.children ?? [], id);
    if (sub) return [n, ...sub];
  }
  return null;
}

// NewRequest walks the problem catalog with buttons, then collects details and photos.
// Every branch also offers "Other": the resident describes the problem in free text.
// From the price list it starts at the service's catalog problem (nodeId) or orders the service directly.
export function NewRequest({ lang, premises, incidents, onFollowIncident, onBack, onCreated, service }: {
  lang: Lang;
  premises: Premise[];
  incidents: Incident[];
  onFollowIncident: (id: number) => Promise<void>;
  onBack: () => void;
  onCreated: (id: number) => void;
  service?: PublicPrice;
}) {
  const [catalog, setCatalog] = useState<CatalogNode[] | null>(null);
  const [path, setPath] = useState<CatalogNode[]>([]);
  const [other, setOther] = useState(false); // "Other" chosen in the current branch (or at the top level)
  const [premiseId, setPremiseId] = useState(premises[0]?.id ?? 0);
  const [urgent, setUrgent] = useState<"yes" | "no" | "">("");
  const [description, setDescription] = useState("");
  const [files, setFiles] = useState<File[]>([]);
  const [offer, setOffer] = useState(false);
  const [similar, setSimilar] = useState<Request[]>([]);
  const a = useAction();

  useEffect(() => {
    api<CatalogNode[]>("res", "/catalog").then((c) => {
      setCatalog(c);
      if (service?.nodeId) setPath(pathTo(c, service.nodeId) ?? []);
    }).catch((e) => a.setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const current = path[path.length - 1];
  const direct = service && !service.nodeId ? service : null; // price list item without a catalog problem
  const leafId = current && !current.children?.length ? current.id : 0;

  // neighbours' open requests for the same common-area problem
  useEffect(() => {
    setSimilar([]);
    if (!leafId || !premiseId) return;
    api<Request[]>("res", `/resident/similar?premiseId=${premiseId}&nodeId=${leafId}`).then((l) => setSimilar(l ?? [])).catch(() => {});
  }, [leafId, premiseId]);
  const options = current ? current.children ?? [] : catalog ?? [];
  const leaf = current && !current.children?.length ? current : null;
  // the top level gets a virtual "Other" only when the catalog has no root-level catch-all problem
  const showOther = !!current || !(catalog ?? []).some((n) => !n.children?.length);

  const back = () => {
    if (other) setOther(false);
    else if (path.length === 0 || (service && path.length && path[path.length - 1].id === service.nodeId)) onBack();
    else {
      setPath(path.slice(0, -1));
      setUrgent("");
      setOffer(false);
    }
  };

  const submit = () =>
    a.run(async () => {
      const form = new FormData();
      form.set("premiseId", String(premiseId));
      if (other) {
        if (current) form.set("catalogNodeId", String(current.id));
        form.set("other", "true");
      } else if (direct) form.set("serviceId", String(direct.id));
      else if (leaf) form.set("catalogNodeId", String(leaf.id));
      else return;
      form.set("description", description);
      form.set("urgent", urgent);
      form.set("offerAccepted", String(offer));
      files.forEach((f) => form.append("photos", f));
      const r = await api<{ id: number }>("res", "/resident/requests", { body: form });
      haptic("success");
      onCreated(r.id);
    });

  if (!catalog) return <div className="page">{a.error ? <p className="error">{a.error}</p> : t(lang, "loading")}</div>;

  // incidents about exactly this branch: shown before the resident picks a narrower problem
  const branchIncidents = current ? incidents.filter((i) => i.kind === "incident" && i.catalogNodeId === current.id) : [];

  if (!leaf && !other && !direct)
    return (
      <div className="page">
        <button className="small secondary" onClick={back}>← {t(lang, "back")}</button>
        <h1>{current ? nodeTitle(current, lang) : t(lang, "where")}</h1>
        {branchIncidents.map((i) => (
          <IncidentNotice key={i.id} i={i} lang={lang} open onFollow={onFollowIncident}>
            <div className="hint" style={{ marginTop: 8 }}>{t(lang, "otherBelow")}</div>
          </IncidentNotice>
        ))}
        {options.map((n) => (
          <button key={n.id} className="choice" onClick={() => setPath([...path, n])}>
            {nodeTitle(n, lang)}
          </button>
        ))}
        {showOther && (
          <button className="choice choice-other" onClick={() => setOther(true)}>
            {t(lang, "other")}
            <span className="hint">{t(lang, "otherTitle")}</span>
          </button>
        )}
      </div>
    );

  if (leaf && !other && leaf.responsibility === "supplier")
    return (
      <div className="page">
        <button className="small secondary" onClick={back}>← {t(lang, "back")}</button>
        <h1>{nodeTitle(leaf, lang)}</h1>
        <div className="notice">
          <b>{t(lang, "supplierZone")}</b>
          <p>{pick(lang, leaf.supplierContactUz, leaf.supplierContactRu)}</p>
        </div>
      </div>
    );

  // the details form: a catalog problem, "Other" in a branch, or a price list service
  const node = other || direct ? null : leaf!;
  const paidLeaf = direct ? direct.priceType !== "free" : !!node && node.responsibility === "owner" && node.priceType !== "free";
  const title = other ? t(lang, "otherTitle") : direct ? pick(lang, direct.titleUz, direct.titleRu) : nodeTitle(node!, lang);
  const serviceTitle = direct ? title : node ? pick(lang, node.serviceTitleUz, node.serviceTitleRu) ?? title : title;
  const priceText = direct ? priceLabel(direct.priceType, direct.price, direct.unit, lang)
    : node ? priceLabel(node.priceType ?? "estimate", node.price, node.unit, lang) : "";
  const premise = premises.find((p) => p.id === premiseId);
  const pathIds = path.map((n) => n.id);
  // incidents of this premise on the chosen problem (exact: the request will join it) or on a wider branch
  // (folded: the resident has already said their problem is a different one)
  const known = incidents.filter((i) =>
    i.kind === "incident" && i.catalogNodeId != null && pathIds.includes(i.catalogNodeId) && premise &&
    (i.houseId == null || i.houseId === premise.houseId) && (i.entrance == null || i.entrance === premise.entrance));
  const exact = (i: Incident) => !!node && i.catalogNodeId === node.id;
  const followRequest = (id: number) =>
    a.run(async () => {
      await api("res", `/resident/requests/${id}/follow`, { body: {} });
      onCreated(id);
    });
  const notice = node && pick(lang, node.emergencyNoticeUz, node.emergencyNoticeRu);
  const question = node && pick(lang, node.urgentQuestionUz, node.urgentQuestionRu);
  const hint = other ? t(lang, "otherHint") : node && pick(lang, node.hintUz, node.hintRu);
  const requiresPhoto = !!node?.requiresPhoto;
  const isOther = other || (!!node && path.length === 1); // free text, or a root leaf such as "Other problem"
  const missingPhoto = requiresPhoto && files.length === 0;
  const missingAnswer = !!question && urgent === "";
  const missingDescription = isOther && description.trim() === "";
  const missingOffer = paidLeaf && !offer;

  return (
    <div className="page">
      <button className="small secondary" onClick={back}>← {t(lang, "back")}</button>
      <h1>{title}</h1>
      {(path.length > 0 || other) && (
        <p className="hint">{[...path.map((n) => nodeTitle(n, lang)), ...(other ? [t(lang, "other")] : [])].join(" › ")}</p>
      )}

      {notice && (
        <div className="notice danger">
          {notice}
          {notice.includes("104") && (
            <p><a className="btn" href="tel:104">{t(lang, "call104")}</a></p>
          )}
        </div>
      )}
      {known.map((i) => (
        <IncidentNotice key={i.id} i={i} lang={lang} open={exact(i)} label={exact(i) ? t(lang, "knownIssue") : undefined}
          onFollow={onFollowIncident}>
          {exact(i) && <div className="hint" style={{ marginTop: 8 }}>{t(lang, "otherProblem")}</div>}
        </IncidentNotice>
      ))}
      {similar.length > 0 && (
        <div className="notice">
          <b>{t(lang, "similarExists")}</b>
          {similar.map((r) => (
            <div key={r.id} className="card">
              №{r.id} · {(lang === "uz" ? r.categoryUz : r.categoryRu) ?? ""} · {fmtDateTime(r.createdAt)}
              <p><button className="block" disabled={a.busy} onClick={() => followRequest(r.id)}>{t(lang, "joinRequest")}</button></p>
            </div>
          ))}
          <div className="hint">{t(lang, "otherProblem")}</div>
        </div>
      )}
      {hint && <div className="notice">{hint}</div>}
      {paidLeaf && (
        <div className="notice">
          <b>
            {t(lang, "paidService")}: {serviceTitle} — {priceText}
          </b>
          <div className="hint">{t(lang, "paidHint")}</div>
          <label className="row" style={{ color: "inherit", marginTop: 8 }}>
            <input type="checkbox" checked={offer} onChange={(e) => setOffer(e.target.checked)} />
            {t(lang, "acceptOffer")}
          </label>
        </div>
      )}

      {premises.length > 1 && (
        <>
          <label>{t(lang, "premise")}</label>
          <select value={premiseId} onChange={(e) => setPremiseId(Number(e.target.value))}>
            {premises.map((p) => (
              <option key={p.id} value={p.id}>
                {premiseLabel({ houseName: p.house, premiseNumber: p.number, premiseKind: p.kind }, lang)}
              </option>
            ))}
          </select>
        </>
      )}

      {question && (
        <>
          <label>{question}</label>
          <div className="row">
            <button className={`choice ${urgent === "yes" ? "selected" : ""}`} style={{ flex: 1 }} onClick={() => setUrgent("yes")}>{t(lang, "yes")}</button>
            <button className={`choice ${urgent === "no" ? "selected" : ""}`} style={{ flex: 1 }} onClick={() => setUrgent("no")}>{t(lang, "no")}</button>
          </div>
        </>
      )}

      <label>{t(lang, "description")}</label>
      <textarea
        value={description}
        onChange={(e) => setDescription(e.target.value)}
        placeholder={isOther ? t(lang, "descriptionReq") : t(lang, "descriptionPh")}
        maxLength={2000}
        autoFocus={other}
      />

      <label>{t(lang, "photos")} {requiresPhoto && "*"}</label>
      <PhotoPicker files={files} onChange={setFiles} lang={lang} />

      {a.error && <p className="error">{a.error === "photo_required" ? t(lang, "photoRequired") : a.error}</p>}
      <p className="row">
        <GuardButton className="block" busy={a.busy} onClick={submit}
          missing={missingAnswer ? t(lang, "answerQuestion") : missingDescription ? t(lang, "descriptionReq")
            : missingPhoto ? t(lang, "photoRequired") : missingOffer ? t(lang, "acceptOfferNeeded") : !premiseId && t(lang, "premise")}>
          {t(lang, "submit")}
        </GuardButton>
      </p>
      {missingAnswer && <p className="hint">{t(lang, "answerQuestion")}</p>}
      {missingDescription && <p className="hint">{t(lang, "descriptionReq")}</p>}
      {missingPhoto && <p className="hint">{t(lang, "photoRequired")}</p>}
      {missingOffer && <p className="hint">{t(lang, "acceptOfferNeeded")}</p>}
    </div>
  );
}
