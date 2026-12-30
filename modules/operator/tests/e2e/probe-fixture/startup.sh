#!/bin/sh
set -eu
rm -f /usr/share/nginx/html/startup /usr/share/nginx/html/ready
(sleep 25; touch /usr/share/nginx/html/startup; sleep 20; touch /usr/share/nginx/html/ready) &
# Keep the fixture witness independent of access log format, protocol
# version and header changes in the base image. No headers are recorded.
cat > /tmp/probe-nginx.conf <<'EOF'
events {}
http {
  log_format probe 'probe $uri $status';
  access_log /dev/stdout probe;
  server {
    listen 80;
    root /usr/share/nginx/html;
    location / { }
  }
}
EOF
nginx -c /tmp/probe-nginx.conf -g 'daemon off;' &
server=$!
shutdown() {
  trap - TERM QUIT
  kill -QUIT "$server"
  wait "$server"
  printf '%s' 'nginx exited gracefully' > /dev/termination-log
  exit 0
}
trap shutdown TERM QUIT
wait "$server"
