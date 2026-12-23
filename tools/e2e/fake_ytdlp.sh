#!/bin/sh
echo "$*" >> "$FAKE_DIR/args.log"
case " $* " in
*" -J "*)
  case " $* " in
  *" --flat-playlist "*)
    echo '{"title":"Lista Teste","entries":[{"id":"v1","title":"Um","url":"https://www.youtube.com/watch?v=v1"},{"id":"v1","title":"Um","url":"https://www.youtube.com/watch?v=v1"},{"id":"v2","title":"Dois","url":"https://www.youtube.com/watch?v=v2"}]}' ;;
  *)
    echo '{"id":"abc","title":"Video Teste","duration":10,"thumbnail":"https://i.ytimg.com/x.jpg","uploader":"Canal","formats":[{"format_id":"18","ext":"mp4","vcodec":"avc1","acodec":"mp4a","height":360,"filesize":1000},{"format_id":"137","ext":"mp4","vcodec":"avc1","acodec":"none","height":1080,"filesize":5000},{"format_id":"140","ext":"m4a","vcodec":"none","acodec":"mp4a","filesize":2000,"tbr":128}]}' ;;
  esac
  exit 0 ;;
esac
if [ -n "$FAKE_WEBMFAIL" ]; then echo "ERROR: Postprocessing: Conversion failed!" >&2; exit 1; fi
if [ -n "$FAKE_AUTH" ]; then echo "ERROR: [youtube] abc: Sign in to confirm you're not a bot" >&2; exit 1; fi
out=""; home=""; link=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) case "$2" in chapter:*) ;; *) out="$2" ;; esac; shift ;;
    -P) case "$2" in home:*) home="${2#home:}" ;; esac; shift ;;
    http*) link="$1" ;;
  esac
  shift
done
id="${link##*v=}"
out=$(printf '%s' "$out" | sed "s/%(title)s/t_$id/; s/%(ext)s/mp4/")
if [ -n "$home" ]; then out="$home/$out"; fi
mkdir -p "$(dirname "$out")"
echo "[download] Destination: $out.f137.mp4"
echo "GDLPROG  50.0% 1.0MiB/s 00:05"
if [ -n "$FAKE_SLOW" ]; then sleep 29.71; fi
echo "[download] Destination: $out.f140.m4a"
echo "GDLPROG 100.0% 2.0MiB/s 00:00"
echo "[Merger] Merging formats into \"$out\""
printf '\000\000\000\030ftypisom\000\000\000\000isomiso2' > "$out"
exit 0
