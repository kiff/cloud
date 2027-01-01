package contract

// CodeSiteRefused is the connection's code, beside refused_by RefusedByConnection and sent false, for a page whose site turned the
// browser away. It stands for two calls that nothing tells apart: one the site itself refused, so it got the page's address, and
// one the connection stopped since the site had refused an earlier one, so nothing left. Sent false says that no step ran on the
// page, and not that nothing reached the site: a line by this code says "at most".
const CodeSiteRefused = "site_refused"
