#!/bin/sh
set -eu
rm -f /usr/share/nginx/html/startup
(sleep 25; touch /usr/share/nginx/html/startup) &
exec nginx -g 'daemon off;'
