// Voice and camera: listening, speaking, live camera, snapshots and photo editing.
"use strict";
async function listen() {
  try {
    mic = true;
    await api("listen");
    presence();
    compose();
  } catch (e) {
    endLive();
    throw e;
  }
}
async function startVoice() {
  if (pending) return inspect(pending.id);
  await api("micPermission");
  speech = true;
  await listen();
}
async function speak(text) {
  talking = true;
  live.level(0.52);
  compose();
  presence();
  await api("say", { text });
}
let watching = false,
  watchJob = "";
function endLive() {
  speech = mic = talking = watching = false;
  awaitJob = watchJob = "";
  if (video) {
    video.getTracks().forEach((t) => t.stop());
    video = null;
    $("video").srcObject = null;
    $("#camera").hidden = true;
  }
  api("stop");
  if (S) {
    renderChat();
  }
}
function cameraInfo() {
  if (!model()) return chooseModel();
  confirmAction(
    "Kamera verbinden",
    "Das Modell " +
      model().name +
      " erhält pro Frage ein Standbild. „Beobachten“ sendet wiederholt Bilder und kann Kosten verursachen. Bilder bleiben im Chat. Beim Verlassen der App stoppt die Kamera.",
    "Starten",
    async () => {
      close();
      endLive();
      await api("cameraPermission");
      if (photo) {
        await api("remove", { kind: "photo", id: photo });
        photo = "";
      }
      video = await navigator.mediaDevices.getUserMedia({
        video: { facingMode: { ideal: "environment" }, width: { ideal: 960 } },
        audio: false,
      });
      $("video").srcObject = video;
      $("#camera").hidden = false;
      $("#camera .row").replaceChildren(
        btn("Beobachten", observe, "tinted"),
        ico("x", "Kamera stoppen", endLive),
      );
      renderChat();
    },
  );
}
async function snapshot() {
  const source = $("video"),
    c = make("canvas");
  if (!source.videoWidth) throw new Error("Kamera noch nicht bereit.");
  c.width = source.videoWidth;
  c.height = source.videoHeight;
  c.getContext("2d").drawImage(source, 0, 0);
  return api("frame", { data: c.toDataURL("image/jpeg", 0.82).split(",")[1] });
}
async function observe() {
  if (watching) {
    endLive();
    return;
  }
  let prompt =
    entry.value.trim() ||
    "Was fällt auf? Beschreibe relevante Veränderungen kurz.";
  watching = true;
  let session = uid();
  watchJob = session;
  const b = $("#camera button");
  b.textContent = "Stoppen";
  try {
    for (let n = 0; n < 12 && video && watchJob === session; n++) {
      if (pending || speech || modal.open) break;
      entry.value = prompt;
      await send();
      do {
        await new Promise((r) => setTimeout(r, 4000));
      } while (pending && pending.status !== "waiting" && watchJob === session);
      if (pending || recent[0]?.status !== "done") break;
    }
  } finally {
    if (session === watchJob) {
      watching = false;
      b.textContent = "Beobachten";
    }
  }
}
function localEdit() {
  sheet("Foto anpassen");
  let pic = image(photo, "result-img");
  C.append(pic);
  const roles = ["Helligkeit", "Kontrast", "Sättigung"];
  let options = roles.map((v) => {
    let i = field(v, "", "range");
    i.max = 200;
    i.value = 100;
    return i;
  });
  let filter = () =>
    ["brightness", "contrast", "saturate"]
      .map((v, j) => v + "(" + options[j].value + "%)")
      .join(" ");
  options.forEach((e) => (e.oninput = () => (pic.style.filter = filter())));
  let angle = 0;
  C.append(
    btn("90° drehen", () => {
      angle = (angle + 90) % 360;
      pic.style.transform = "rotate(" + angle + "deg) scale(.76)";
    }),
  );
  action("Übernehmen", async () => {
    let c = make("canvas"),
      w = pic.naturalWidth,
      h = pic.naturalHeight;
    c.width = angle % 180 ? h : w;
    c.height = angle % 180 ? w : h;
    const g = c.getContext("2d");
    g.translate(c.width / 2, c.height / 2);
    g.rotate((angle / 180) * Math.PI);
    g.filter = filter();
    g.drawImage(pic, -w / 2, -h / 2);
    let updated = await api("frame", {
      data: c.toDataURL("image/jpeg", 0.95).split(",")[1],
    });
    await api("remove", { kind: "photo", id: photo });
    photo = updated;
    close();
    renderChat();
  });
  action("Datei sichern", () => pick("savePhoto", { id: photo }), "");
}
