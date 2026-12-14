import { useEffect, useRef, useState } from "react";
import { AppState, Button, ScrollView, Text, TextInput, View } from "react-native";

import Mobilenet from "./modules/mobilenet";

type Peer = { node_id: string; name: string; online: boolean };
type Status = { state: string; error?: string; self?: string; peers: Peer[] };
type Info = { ok: boolean; ms: number; status?: number; body?: string; error?: string };

const NAME = "rift-phone";

function now() {
  return new Date().toLocaleTimeString();
}

export default function App() {
  const [join, setJoin] = useState("");
  const [status, setStatus] = useState<Status>({ state: "idle", peers: [] });
  const [infos, setInfos] = useState<Record<string, Info>>({});
  const [log, setLog] = useState<string[]>([]);
  const peers = useRef<Peer[]>([]);
  const wentBackground = useRef<number | null>(null);

  const add = (line: string) => setLog((l) => [`${now()} ${line}`, ...l].slice(0, 50));

  useEffect(() => {
    if (Mobilenet.joined()) Mobilenet.start("", NAME);
    const t = setInterval(() => {
      const s = JSON.parse(Mobilenet.status()) as Status;
      peers.current = s.peers;
      setStatus(s);
    }, 1000);
    return () => clearInterval(t);
  }, []);

  // R1/D3: after returning to the foreground, retry until the first device answers and record the delay.
  useEffect(() => {
    const sub = AppState.addEventListener("change", async (state) => {
      if (state === "background") {
        wentBackground.current = Date.now();
        add("切到后台");
        return;
      }
      if (state !== "active" || wentBackground.current === null) return;
      const away = Math.round((Date.now() - wentBackground.current) / 1000);
      wentBackground.current = null;
      const back = Date.now();
      add(`回到前台（在后台 ${away} 秒）`);
      for (let i = 0; i < 60; i++) {
        const target = peers.current.find((p) => p.online) ?? peers.current[0];
        if (target) {
          const info = JSON.parse(await Mobilenet.info(target.node_id)) as Info;
          if (info.ok) {
            add(`重连成功：${target.name}，回前台后 ${Date.now() - back} ms（本次请求 ${info.ms} ms）`);
            return;
          }
        }
        await new Promise((r) => setTimeout(r, 500));
      }
      add("回前台 30 秒内没有请求成功");
    });
    return () => sub.remove();
  }, []);

  const ask = async (p: Peer) => {
    const info = JSON.parse(await Mobilenet.info(p.node_id)) as Info;
    setInfos((m) => ({ ...m, [p.node_id]: info }));
    add(
      `${p.name}：${info.ok ? "成功" : "失败"} ${info.ms} ms ${info.status ?? ""} ${info.error ?? (info.ok ? "" : (info.body ?? "").slice(0, 120))}`,
    );
  };

  return (
    <ScrollView contentContainerStyle={{ padding: 20, paddingTop: 60, gap: 12 }}>
      <Text style={{ fontSize: 20, fontWeight: "600" }}>Rift 原型 C</Text>
      <Text>
        状态：{status.state}
        {status.self ? `（本机 ${status.self}）` : ""}
      </Text>
      {status.error ? <Text style={{ color: "red" }}>{status.error}</Text> : null}
      {status.state === "idle" || status.state === "error" ? (
        <View style={{ gap: 8 }}>
          <TextInput
            placeholder="粘贴加入命令"
            value={join}
            onChangeText={setJoin}
            autoCapitalize="none"
            style={{ borderWidth: 1, borderColor: "#ccc", padding: 8 }}
          />
          <Button title="加入并连接" onPress={() => Mobilenet.start(join.trim(), NAME)} />
        </View>
      ) : null}
      <Text style={{ fontWeight: "600" }}>设备（{status.peers.length}）</Text>
      {status.peers.map((p) => (
        <View key={p.node_id} style={{ gap: 4 }}>
          <Text>
            {p.name} · {p.online ? "在线" : "离线"}
          </Text>
          <Button title="请求 /v1/info" onPress={() => ask(p)} />
          {infos[p.node_id] ? (
            <Text numberOfLines={4} style={{ fontSize: 12 }}>
              {infos[p.node_id].ok ? infos[p.node_id].body : infos[p.node_id].error}
            </Text>
          ) : null}
        </View>
      ))}
      <Text style={{ fontWeight: "600" }}>记录</Text>
      {log.map((l, i) => (
        <Text key={i} style={{ fontSize: 12 }}>
          {l}
        </Text>
      ))}
    </ScrollView>
  );
}
