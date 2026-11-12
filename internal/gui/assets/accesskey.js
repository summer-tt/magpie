// Account access keys in the provider editor, loaded only when needed.
window.planAccessKeyFields = function (wrap, access, pr, draft, presetID, p) {
  let accessAt = () => {}, accessShown = () => true;
  const aws = access.vendor === "aws";
  const tc = access.vendor === "tencent";
  const bl = access.vendor === "bailian" || access.vendor === "alibaba" && (presetID === "bailian-token-plan" || [p?.chat, p?.anthropic, p?.responses].some((base) => base?.includes("token-plan.cn-beijing.maas.aliyuncs.com")));
  const idName = tc ? t("SecretId") : aws ? t("Access key ID") : t("AccessKey ID");
  const secretName = tc ? t("SecretKey") : aws ? t("Secret access key") : bl ? t("AccessKey Secret") : t("Secret Access Key");
  if (draft.accessKeyID === undefined) draft.accessKeyID = access.id || "";
  const ak = input(draft.accessKeyID, idName);
  ak.classList.add("volc-ak");
  ak.oninput = () => { draft.accessKeyID = ak.value.trim(); };
  const saved = access.secretSet && !draft.clearAccessKey;
  const sk = input(draft.secretAccessKey || "", saved ? t("saved · paste a new one to replace it") : secretName, "password");
  sk.classList.add("volc-sk");
  sk.oninput = () => { draft.secretAccessKey = sk.value.trim(); };
  sk.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Escape") cancelEdit(); };
  const pair = el("div", "pair");
  pair.append(sk);
  let dropToken = () => {};
  if (saved) {
    const side = el("div", "side");
    const drop = el("button", "text", t("Remove"));
    drop.onclick = () => {
      draft.clearAccessKey = true;
      draft.accessKeyID = draft.secretAccessKey = draft.sessionToken = "";
      ak.value = sk.value = "";
      sk.placeholder = secretName;
      drop.remove();
      dropToken();
    };
    side.append(drop);
    pair.append(side);
  }
  const rows = [
    ...field(idName, ak, access.vendor === "alibaba" ? t(ALI_RAM) : ""),
    ...field(secretName, pair, aws
      ? t("In place of the API key: an AWS access key that may call Bedrock, which signs each request. A temporary key needs its session token too.")
      : tc
       ? t("Optional, for Token Plan Enterprise only: with the Tencent Cloud account's API key (console → Access management → API keys; a sub-user's that may read TokenHub is enough), the Usage page shows the plan's usage. Requests use the plan's API key alone; the personal plan needs nothing more.")
      : bl
        ? t("The Bailian Token Plan's monthly usage is told only to the Alibaba Cloud account's access key (RAM console → AccessKeys), not to the plan's sk- key. Give its AccessKey ID and Secret here for the Usage page to show the month's used share and credits; it must be the account the plan is subscribed on, as several sk- keys don't mean several plans. It is used for nothing else.")
      : access.vendor === "alibaba"
       ? t("Optional: with the Alibaba Cloud account's AccessKey (console → AccessKey), the Usage page shows the plan's usage. Requests use the plan's API key alone.")
       : t("Optional: with the account's access key (Volcengine console → API Access Keys), the Usage page shows the plan's 5-hour, weekly and monthly windows. Requests use the plan's API key alone.")),
  ];
  wrap.append(...rows);
  if (aws) import("./awstoken.js").then(() => { dropToken = awsToken(rows.at(-1), access, draft); }, () => {});
  // the plan at some regions only (Tencent's 企业版)
  const at = pr?.accessKeyRegions;
  if (at?.length) {
    accessAt = (r) => {
      const on = !r || at.includes(r.id) || !regionAt(pr, draft);
      for (const x of rows) x.hidden = !on;
    };
    accessShown = () => !rows[0].hidden;
  }
  return { at: accessAt, shown: accessShown };
};
