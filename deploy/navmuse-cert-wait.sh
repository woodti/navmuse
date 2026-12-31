#!/bin/sh
# /usr/local/sbin/navmuse-cert-wait, run every 5 minutes by navmuse-cert-wait.timer.
# Waits for nav.wooddata.cn to point here, gets a certificate, switches nginx
# to HTTPS and disables itself.
set -e
host=nav.wooddata.cn
ip=$(getent ahostsv4 "$host" | awk '{print $1; exit}')
[ "$ip" = "154.64.244.76" ] || exit 0
certbot certonly --webroot -w /var/www/acme -d "$host" --non-interactive --keep-until-expiring \
  --deploy-hook "systemctl reload nginx"
install -m 644 /opt/navmuse/nginx.conf "/etc/nginx/sites-enabled/$host.conf"
nginx -t && systemctl reload nginx
systemctl disable --now navmuse-cert-wait.timer
echo "HTTPS enabled for $host"
