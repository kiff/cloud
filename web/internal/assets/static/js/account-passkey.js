// Settings › Account's "Add a passkey": the passkey is made in this browser
// (RP ID kiff.dev, user verified, ES256) for the flow the API started, and
// the add is approved by the API's own rule:
//  - the person's own passkey signs the add request, when they have one;
//  - else, only where nobody on the account can sign, the code the API sent
//    to the account's email (that passkey approves nothing for a day).
// The page posts the add's body exactly as it signed it. The API checks
// every part of it; nothing here is trusted.
(function () {
  "use strict";
  var enc = new TextEncoder();
  var form = document.querySelector("form[data-passkey-add]");
  if (!form) return;
  var status = form.querySelector("[data-passkey-status]");
  var codeBox = form.querySelector(".st-passkey-code");
  var codeLine = form.querySelector("[data-passkey-code-line]");
  var button = form.querySelector("button[type=submit]");
  var flow = null;

  function say(words) { status.textContent = words; }

  function b64url(buf) {
    var bytes = new Uint8Array(buf), s = "";
    for (var i = 0; i < bytes.length; i++) s += String.fromCharCode(bytes[i]);
    return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  }

  function unb64url(s) {
    s = s.replace(/-/g, "+").replace(/_/g, "/");
    while (s.length % 4) s += "=";
    var bin = atob(s), out = new Uint8Array(bin.length);
    for (var i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
    return out;
  }

  function hex(buf) {
    return Array.from(new Uint8Array(buf)).map(function (b) { return b.toString(16).padStart(2, "0"); }).join("");
  }

  async function post(path, body) {
    var r = await fetch(path, { method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/json" }, body: body });
    var data = {};
    try { data = await r.json(); } catch (e) {}
    return { status: r.status, data: data };
  }

  function refusal(r) {
    if (r.status === 401) return "Sign in again, then add the passkey.";
    return (r.data && r.data.message) || "The passkey wasn't added. Nothing changed.";
  }

  async function start() {
    var r = await post("/dashboard/passkeys/start", "{}");
    if (r.status !== 200) { say(refusal(r)); return; }
    flow = r.data;
    if (flow.path === "email") {
      codeBox.hidden = false;
      codeLine.textContent = "We sent a code to your account's email. Enter it here to add a passkey.";
      form.elements.namedItem("code").focus();
      say("");
      return;
    }
    say(flow.message || "Approve adding this passkey with a passkey you already have.");
    await add("");
  }

  async function add(code) {
    var name = String(form.elements.namedItem("name").value || "").trim() || "This computer";
    var cred = await navigator.credentials.create({
      publicKey: {
        challenge: unb64url(flow.challenge),
        rp: { id: flow.rp_id, name: "KIFF" },
        user: { id: unb64url(flow.user_id), name: name, displayName: name },
        pubKeyCredParams: [{ type: "public-key", alg: -7 }],
        authenticatorSelection: { userVerification: "required", residentKey: "preferred" },
        excludeCredentials: (flow.exclude || []).map(function (id) { return { type: "public-key", id: unb64url(id) }; }),
        attestation: "none",
        timeout: 120000,
      },
    });
    var body = JSON.stringify({
      flow_id: flow.flow_id,
      code: code,
      name: name,
      client_data_json: b64url(cred.response.clientDataJSON),
      attestation_object: b64url(cred.response.attestationObject),
    });
    var approval = "";
    if (flow.path === "passkey") {
      var at = new Date().toISOString().replace(/\.\d{3}Z$/, "Z");
      var m = ["kiff.request.v1", flow.account, "POST", "/v1/me/passkeys/browser",
        hex(await crypto.subtle.digest("SHA-256", enc.encode(body))), at].join("\n");
      var got = await navigator.credentials.get({
        publicKey: { challenge: await crypto.subtle.digest("SHA-256", enc.encode(m)), rpId: "kiff.dev", userVerification: "required", timeout: 60000 },
      });
      var a = {
        credential_id: b64url(got.rawId),
        client_data_json: b64url(got.response.clientDataJSON),
        authenticator_data: b64url(got.response.authenticatorData),
        signature: b64url(got.response.signature),
      };
      approval = "t=" + at + ",a=" + b64url(enc.encode(JSON.stringify(a)));
    }
    var r = await post("/dashboard/passkeys/add", JSON.stringify({ body: body, passkey: approval }));
    if (r.status !== 201) {
      say(refusal(r));
      // A wrong code keeps the flow, until its tries run out.
      if (!(r.data && r.data.error === "code_wrong")) { flow = null; codeBox.hidden = true; }
      return;
    }
    var held = r.data && r.data.passkey && r.data.passkey.approves_from;
    say(held
      ? "Passkey added. It approves nothing until " + new Date(held).toLocaleString() + ": anyone who runs this account has a day to stop it if it wasn't you."
      : "Passkey added. You can remove it here at any time.");
    flow = null;
    codeBox.hidden = true;
    setTimeout(function () { location.reload(); }, 2500);
  }

  form.addEventListener("submit", function (ev) {
    ev.preventDefault();
    if (!window.PublicKeyCredential || !navigator.credentials || !crypto.subtle) {
      say("This browser or key can't make a passkey KIFF accepts.");
      return;
    }
    button.disabled = true;
    var step = flow && flow.path === "email" ? add(String(form.elements.namedItem("code").value || "").trim()) : start();
    step.catch(function () {
      say("The passkey wasn't made. Nothing changed.");
    }).finally(function () { button.disabled = false; });
  });
})();
