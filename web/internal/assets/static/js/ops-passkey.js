// A money write in /ops (bonus credits, an account's rate) is approved with
// the operator's own KIFF passkey, for exactly the request the API gets.
//
// On submit, a form marked data-kiff-money:
//  1. makes the API body from its fields, in the order data-body names them
//     ("name" is a string, "name:int" a whole number);
//  2. asks the operator's passkey (RP ID kiff.dev, user verified) to sign
//     the challenge base64url(sha256(m)), where m is the API's request
//     message: kiff.request.v1, the operator's account, POST, the API path,
//     sha256(body) in hex, and the time, one per line;
//  3. posts the body, exactly as signed, and the approval
//     (t=<time>,a=<base64url of the assertion's JSON>) to the console, which
//     sends both to the API as they are.
// The API checks every part of it; nothing here is trusted.
(function () {
  "use strict";
  var enc = new TextEncoder();

  function b64url(buf) {
    var bytes = new Uint8Array(buf);
    var s = "";
    for (var i = 0; i < bytes.length; i++) s += String.fromCharCode(bytes[i]);
    return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  }

  function hex(buf) {
    return Array.from(new Uint8Array(buf))
      .map(function (b) { return b.toString(16).padStart(2, "0"); })
      .join("");
  }

  function bodyOf(form) {
    var out = {};
    form.getAttribute("data-body").split(",").forEach(function (spec) {
      var parts = spec.split(":");
      var el = form.elements.namedItem(parts[0]);
      var v = el ? String(el.value).trim() : "";
      out[parts[0]] = parts[1] === "int" ? parseInt(v, 10) : v;
    });
    return JSON.stringify(out);
  }

  function say(form, words) {
    var s = form.querySelector(".ops-money-status");
    if (s) s.textContent = words;
  }

  async function approve(form) {
    if (!window.PublicKeyCredential || !navigator.credentials || !crypto.subtle) {
      say(form, "This browser can't use a passkey. Nothing changed.");
      return;
    }
    var body = bodyOf(form);
    var at = new Date().toISOString().replace(/\.\d{3}Z$/, "Z");
    var m = [
      "kiff.request.v1",
      form.getAttribute("data-operator-tenant"),
      "POST",
      form.getAttribute("data-api-path"),
      hex(await crypto.subtle.digest("SHA-256", enc.encode(body))),
      at,
    ].join("\n");
    var challenge = await crypto.subtle.digest("SHA-256", enc.encode(m));
    say(form, "Approve it with your passkey.");
    var cred = await navigator.credentials.get({
      publicKey: { challenge: challenge, rpId: "kiff.dev", userVerification: "required", timeout: 60000 },
    });
    var r = cred.response;
    var assertion = {
      credential_id: b64url(cred.rawId),
      client_data_json: b64url(r.clientDataJSON),
      authenticator_data: b64url(r.authenticatorData),
      signature: b64url(r.signature),
    };
    form.elements.namedItem("body").value = body;
    form.elements.namedItem("passkey").value = "t=" + at + ",a=" + b64url(enc.encode(JSON.stringify(assertion)));
    form.submit();
  }

  document.addEventListener("submit", function (ev) {
    var form = ev.target;
    if (!form || !form.hasAttribute || !form.hasAttribute("data-kiff-money")) return;
    ev.preventDefault();
    approve(form).catch(function () {
      say(form, "Your passkey didn't approve it. Nothing changed.");
    });
  });
})();
