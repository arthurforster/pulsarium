#!/bin/sh
# Starts an image with the restrictions of compose.yaml and checks that it
# serves MCP, refuses requests without the token, and stops cleanly.
set -eu

image=$1
name=pulsarium-smoke-$$
token=$(head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n')

cleanup() {
	docker rm -f "$name" >/dev/null 2>&1 || true
}
trap cleanup EXIT

docker run -d --name "$name" --read-only --cap-drop ALL --security-opt no-new-privileges \
	--memory 128m --memory-swap 128m --pids-limit 64 --tmpfs /data:uid=568,gid=568,mode=700 \
	-e MCP_TOKEN="$token" -e SYNC_TIMES=off -p 127.0.0.1::8080 "$image" >/dev/null
address=$(docker port "$name" 8080/tcp)

tries=0
until docker exec "$name" /pulsarium healthcheck 2>/dev/null; do
	tries=$((tries + 1))
	if [ "$tries" -ge 20 ]; then
		docker logs "$name" >&2
		echo "the service does not become healthy" >&2
		exit 1
	fi
	sleep 0.5
done

# request prints the status of a tools/list request with the given token.
request() {
	curl --noproxy '*' -s -o /dev/null -w '%{http_code}' "http://$address/mcp" \
		-H "Authorization: Bearer $1" -H 'Content-Type: application/json' \
		-H 'Accept: application/json, text/event-stream' \
		-d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'
}

expect() {
	if [ "$2" != "$3" ]; then
		echo "$1: got $2, want $3" >&2
		exit 1
	fi
}

expect "status with the token" "$(request "$token")" 200
expect "status with a wrong token" "$(request wrong)" 401
expect "status of an upload without a key" "$(curl --noproxy '*' -s -o /dev/null -w '%{http_code}' -d '{}' "http://$address/upload")" 401
expect "status of the web interface" "$(curl --noproxy '*' -s -o /dev/null -w '%{http_code}' "http://$address/")" 200
docker stop -t 10 "$name" >/dev/null
expect "exit code" "$(docker inspect -f '{{.State.ExitCode}}' "$name")" 0
echo "smoke test passed"
