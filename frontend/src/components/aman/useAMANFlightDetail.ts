import {useEffect, useRef, useState} from "react";
import {useAuth0} from "@auth0/auth0-react";
import {requireAccessToken} from "@/lib/authenticated-fetch";
import {fetchAMANFlightDetail, type AMANFlightDetail} from "@/api/aman-detail";
import type {BoardContext} from "@/api/sessions";

export function useAMANFlightDetail(airport: string, callsign: string, revision?: number, board?: BoardContext) {
  const {getAccessTokenSilently} = useAuth0();
  const [detail, setDetail] = useState<AMANFlightDetail | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const detailKey = JSON.stringify([airport, callsign, board]);
  const loadedDetailKey = useRef<string | null>(null);

  useEffect(() => {
    const abort = new AbortController();
    void (async () => {
      if (loadedDetailKey.current !== detailKey) {
        setLoading(true);
        setDetail(null);
      }
      setError(null);
      try {
        const token = requireAccessToken(await getAccessTokenSilently());
        const value = await fetchAMANFlightDetail(token, airport, callsign, abort.signal, board);
        if (!abort.signal.aborted) {
          loadedDetailKey.current = detailKey;
          setDetail(value);
        }
      } catch (reason) {
        if (!abort.signal.aborted) {
          loadedDetailKey.current = null;
          setDetail(null);
          setError(reason instanceof Error ? reason.message : "Unable to load AMAN flight detail.");
        }
      } finally {
        if (!abort.signal.aborted) setLoading(false);
      }
    })();
    return () => abort.abort();
  }, [airport, callsign, revision, getAccessTokenSilently, detailKey, board]);

  return {detail, error, loading, detailKey};
}
