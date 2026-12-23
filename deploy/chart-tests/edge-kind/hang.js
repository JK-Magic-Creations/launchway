// Holds many requests whose body never ends, each on a connection of its own, with our client certificate:
// node hang.js ADDRESS PATH COUNT SECONDS [BYTES]: each sends BYTES of a body one byte longer (1 when not given). Writes "held N" once, N being the connections still open then.
const fs = require("fs"), tls = require("tls");
const [address, path, count, seconds, bytes = "1"] = process.argv.slice(2);
const body = Buffer.alloc(Number(bytes), "a");
const options = {
  host: address, port: 443, servername: "launchway.example.com", ALPNProtocols: ["http/1.1"],
  ca: fs.readFileSync("/proof/pki/servers.crt"), cert: fs.readFileSync("/proof/pki/good.crt"), key: fs.readFileSync("/proof/pki/good.key"),
};
const open = new Set();
let started = 0, settled = 0;
function one() {
  started++;
  let counted = false;
  const settle = () => { if (!counted) { counted = true; settled++; next(); } };
  const socket = tls.connect(options, () => {
    socket.write(`POST ${path} HTTP/1.1\r\nHost: launchway.example.com\r\nContent-Type: application/json\r\nContent-Length: ${body.length + 1}\r\n\r\n`);
    socket.write(body, settle);
    open.add(socket);
  });
  socket.on("data", () => {});
  socket.on("error", () => settle());
  socket.on("close", () => { open.delete(socket); settle(); });
}
function next() {
  if (started < Number(count)) one();
  else if (settled === Number(count)) setTimeout(() => { console.log(`held ${open.size}`); setTimeout(() => process.exit(0), seconds * 1000); }, 2000);
}
for (let i = 0; i < Math.min(200, Number(count)); i++) one();
