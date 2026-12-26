#!/usr/bin/env bash
set -euo pipefail

CHAIN="AETHERIS-WEB"
ACTION="${1:-start}"

remove_rules() {
  local bin="$1"
  while "$bin" -C INPUT -p tcp -m multiport --dports 80,443 -m conntrack --ctstate NEW -j "$CHAIN" 2>/dev/null; do
    "$bin" -D INPUT -p tcp -m multiport --dports 80,443 -m conntrack --ctstate NEW -j "$CHAIN"
  done
  "$bin" -F "$CHAIN" 2>/dev/null || true
  "$bin" -X "$CHAIN" 2>/dev/null || true
}

apply_v4() {
  remove_rules iptables
  iptables -N "$CHAIN"
  iptables -A "$CHAIN" -s 127.0.0.1 -j RETURN
  iptables -A "$CHAIN" -s 159.194.243.222 -j RETURN
  iptables -A "$CHAIN" -m connlimit --connlimit-above 60 --connlimit-mask 32 --connlimit-saddr -j DROP
  iptables -A "$CHAIN" -m hashlimit --hashlimit-above 120/min --hashlimit-burst 60 --hashlimit-mode srcip --hashlimit-name aetheris_web4 --hashlimit-htable-expire 60000 --hashlimit-htable-max 65536 -j DROP
  iptables -A "$CHAIN" -j RETURN
  iptables -I INPUT 1 -p tcp -m multiport --dports 80,443 -m conntrack --ctstate NEW -j "$CHAIN"
}

apply_v6() {
  if ! command -v ip6tables >/dev/null 2>&1 || ! ip6tables -L INPUT >/dev/null 2>&1; then
    echo "ip6tables unavailable, skipping IPv6 rules" >&2
    return 0
  fi
  remove_rules ip6tables
  ip6tables -N "$CHAIN"
  ip6tables -A "$CHAIN" -s ::1 -j RETURN
  ip6tables -A "$CHAIN" -m connlimit --connlimit-above 60 --connlimit-mask 128 --connlimit-saddr -j DROP
  ip6tables -A "$CHAIN" -m hashlimit --hashlimit-above 120/min --hashlimit-burst 60 --hashlimit-mode srcip --hashlimit-name aetheris_web6 --hashlimit-htable-expire 60000 --hashlimit-htable-max 65536 -j DROP
  ip6tables -A "$CHAIN" -j RETURN
  ip6tables -I INPUT 1 -p tcp -m multiport --dports 80,443 -m conntrack --ctstate NEW -j "$CHAIN"
}

case "$ACTION" in
  start)
    apply_v4
    apply_v6
    ;;
  stop)
    remove_rules iptables
    if command -v ip6tables >/dev/null 2>&1; then
      remove_rules ip6tables
    fi
    ;;
  *)
    echo "Usage: $0 {start|stop}" >&2
    exit 1
    ;;
esac
