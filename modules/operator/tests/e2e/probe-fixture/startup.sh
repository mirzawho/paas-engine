#!/bin/sh
set -eu
rm -f /usr/share/nginx/html/startup /usr/share/nginx/html/ready
(sleep 25; touch /usr/share/nginx/html/startup; sleep 20; touch /usr/share/nginx/html/ready) &
nginx -g 'daemon off;' &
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
