// The cancel link's token rides in its fragment (#token), which the browser
// never sends to a server: it goes into the page's form here, and leaves the
// address bar, so nothing records it. Nothing is removed until the button's
// POST.
(function () {
  "use strict";
  var token = location.hash.slice(1);
  if (token) history.replaceState(null, "", location.pathname);
  var form = document.querySelector("form[data-passkey-cancel]");
  if (!form) return;
  form.elements.namedItem("token").value = token;
})();
