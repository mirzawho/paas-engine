#!/bin/sh
set -eu
rm -f /usr/share/nginx/html/startup /usr/share/nginx/html/ready
(sleep 25; touch /usr/share/nginx/html/startup; sleep 20; touch /usr/share/nginx/html/ready) &
exec nginx -g 'daemon off;'
