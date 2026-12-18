"""Stand-in for Slack and ntfy in the tests: records each POST, answers with a fixed status.

    mockhttp.py <port> <status> <record file>
"""
import http.server, json, sys
port, status, record = int(sys.argv[1]), int(sys.argv[2]), sys.argv[3]
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("content-length", 0))).decode()
        with open(record, "a") as f:
            f.write(json.dumps({"path": self.path, "title": self.headers.get("Title"),
                                "priority": self.headers.get("Priority"), "body": body}) + "\n")
        self.send_response(status); self.end_headers(); self.wfile.write(b"ok")
    def log_message(self, *a): pass
http.server.HTTPServer(("127.0.0.1", port), H).serve_forever()
