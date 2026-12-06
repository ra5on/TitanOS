"use strict";
const actions = {
  play: [
    "Musik abspielen",
    "In der gewählten oder Standard-App",
    {
      query: "Titel, Album, Playlist, Sender oder Podcast",
      kind: ["Art (optional)", { "": "Automatisch", track: "Titel", artist: "Künstler", album: "Album", playlist: "Playlist", genre: "Genre", station: "Radiosender", podcast: "Podcast", audiobook: "Hörbuch" }],
    },
  ],
  spotify: [
    "Spotify",
    "Öffnen, suchen oder abspielen",
    {
      query: "Suche (optional)",
      play: ["Bei Suche", { false: "Nur suchen", true: "Sofort abspielen" }],
    },
  ],
  youtube: ["YouTube", "Öffnen oder suchen", { query: "Suche (optional)" }],
  media: [
    "Wiedergabe",
    "Taste an die aktive Mediensitzung",
    {
      key: [
        "Aktion",
        {
          play: "Weiter",
          pause: "Pause",
          next: "Weiterer Titel",
          previous: "Vorheriger Titel",
          stop: "Stopp",
          forward: "Vorspulen",
          rewind: "Zurückspulen",
          shuffle: "Zufallswiedergabe an",
          like: "Gefällt mir",
        },
      ],
    },
  ],
  volume: [
    "Medienlautstärke",
    "Lautstärke am Gerät",
    { percent: ["Prozent", "number", 50] },
  ],
  alarm: [
    "Wecker stellen",
    "An die Uhr-App übergeben",
    { time: ["Uhrzeit", "time", "07:00"], title: "Bezeichnung (optional)" },
  ],
  timer: [
    "Timer",
    "An die Uhr-App übergeben",
    { minutes: ["Minuten", "number", 5], title: "Bezeichnung (optional)" },
  ],
  alarms: ["Wecker anzeigen", "Uhr-App öffnen"],
  reminder: [
    "Erinnerung",
    "Kyce benachrichtigt dich. Android kann sie verzögern.",
    { title: "Text", minutes: ["In Minuten", "number", 10] },
  ],
  agenda: [
    "Termine lesen",
    "Sichtbare Kalender · Kalenderrecht nötig",
    { date: ["Ab", "date"], days: ["Tage (1–14)", "number", 1] },
  ],
  calendar: [
    "Termin anlegen",
    "Entwurf in der Kalender-App",
    {
      title: "Titel",
      start: ["Beginn", "datetime-local"],
      end: ["Ende (optional)", "datetime-local"],
      location: "Ort (optional)",
    },
  ],
  dial: [
    "Telefon",
    "Nummer in der Telefon-App wählen",
    { number: ["Telefonnummer", "tel"] },
  ],
  sms: [
    "SMS",
    "Entwurf in der Nachrichten-App",
    { number: ["Telefonnummer", "tel"], text: ["Nachricht", "area"] },
  ],
  email: [
    "E-Mail",
    "Entwurf in der Mail-App",
    { to: ["Empfänger", "email"], subject: "Betreff", text: ["Text", "area"] },
  ],
  share: [
    "Teilen",
    "Text an eine selbst gewählte App",
    { text: ["Text", "area"] },
  ],
  contacts: ["Kontakte", "Kontaktliste öffnen"],
  contact: [
    "Kontakt anlegen",
    "Entwurf in der Kontakte-App",
    { name: "Name", number: ["Telefonnummer", "tel"] },
  ],
  map: ["Ort finden", "In einer Karten-App", { query: "Ort oder Adresse" }],
  navigate: [
    "Navigieren",
    "An eine Navigations-App übergeben",
    { query: "Ziel" },
  ],
  browser: [
    "Internetadresse",
    "Im Standardbrowser öffnen",
    { url: ["HTTPS-Adresse", "url"] },
  ],
  chrome: [
    "Chrome",
    "Internetadresse in Chrome öffnen",
    { url: ["HTTPS-Adresse", "url"] },
  ],
  search: [
    "DuckDuckGo im Browser",
    "Ergebnisse in der Browser-App ansehen",
    { query: "Suchbegriff" },
  ],
  battery: ["Akku", "Ladestand und Ladezustand lesen"],
  status: ["Gerätezustand", "Wärme, Speicher, Arbeitsspeicher, Netz und Bluetooth lesen"],
  call: [
    "Anrufen",
    "Kontakt oder Nummer direkt anrufen",
    { name: "Kontaktname (optional, sonst Nummer)", number: ["Nummer (optional)", "tel"] },
  ],
  contact_find: ["Nummer suchen", "Telefonnummer eines Kontakts", { name: "Name" }],
  alarm_dismiss: ["Wecker abschalten", "Nächsten oder einen bestimmten Wecker abschalten", { title: "Bezeichnung (optional)" }],
  alarm_snooze: ["Schlummern", "Klingelnden Wecker verschieben"],
  timer_dismiss: ["Timer beenden", "Laufenden Timer stoppen"],
  event: [
    "Termin eintragen",
    "Direkt im Kalender speichern",
    {
      title: "Titel",
      start: ["Beginn", "datetime-local"],
      end: ["Ende (optional)", "datetime-local"],
      location: "Ort (optional)",
    },
  ],
  event_delete: [
    "Termin löschen",
    "Nach Titel an einem Tag",
    { title: "Titel", date: ["Tag", "date"] },
  ],
  focus: [
    "Schlaf- oder Fokusmodus",
    "Ruhe, Graustufen und dunkles Design",
    {
      kind: ["Modus", { sleep: "Schlafen", focus: "Fokus" }],
      on: ["Zustand", { true: "An", false: "Aus" }],
    },
  ],
  brightness: ["Helligkeit", "Bildschirmhelligkeit", { percent: ["Prozent", "number", 50] }],
  screen_timeout: [
    "Display-Timeout",
    "Abschalten nach",
    { seconds: ["Sekunden", "number", 60] },
  ],
  rotation: [
    "Automatisch drehen",
    "Bildschirmdrehung",
    { on: ["Zustand", { true: "An", false: "Aus" }] },
  ],
  call_answer: ["Anruf annehmen", "Klingelnden Anruf annehmen"],
  call_end: ["Auflegen", "Laufenden Anruf beenden"],
  location: ["Standort", "Aktuellen Ort ermitteln"],
  event_move: [
    "Termin verschieben",
    "Einzeltermin auf neue Zeit",
    { title: "Titel", date: ["Bisheriger Tag", "date"], start: ["Neuer Beginn", "datetime-local"] },
  ],
  message: [
    "Nachricht an Kontakt",
    "WhatsApp oder SMS, du sendest selbst",
    {
      name: "Kontakt",
      text: ["Nachricht", "area"],
      via: ["Weg", { whatsapp: "WhatsApp", sms: "SMS" }],
    },
  ],
  contact_add: [
    "Kontakt speichern",
    "Direkt im Telefonbuch",
    { name: "Name", number: ["Nummer (optional)", "tel"] },
  ],
  schedule: [
    "Einplanen",
    "Erinnerung oder Auftrag zu einer Zeit",
    {
      remind: "Erinnerung (optional)",
      task: "Oder Auftrag für Kyce (optional)",
      time: ["Uhrzeit", "time", "08:00"],
      repeat: ["Wiederholung", { once: "Einmal", daily: "Täglich", weekly: "Wöchentlich" }],
    },
  ],
  reply: [
    "Antworten",
    "In der Benachrichtigung einer App",
    { name: "An (Name)", app: "App (optional)", text: ["Antwort", "area"] },
  ],
  now_playing: ["Was läuft gerade?", "Titel und App der Wiedergabe"],
  notifications: [
    "Benachrichtigungen",
    "Neue Mails, Nachrichten und Hinweise anderer Apps lesen",
    { app: "Nur App (optional, z. B. Gmail)", limit: ["Anzahl", "number", 10] },
  ],
  dnd: [
    "Bitte nicht stören",
    "Störungen ein- oder ausschalten",
    { on: ["Zustand", { true: "An", false: "Aus" }], until: ["Bis (optional)", "time"] },
  ],
  notifications_clear: [
    "Benachrichtigungen entfernen",
    "Eigene sofort, andere Apps nur mit Rückfrage (full-Version)",
    { app: "Nur App (optional, z. B. WhatsApp)" },
  ],
  meeting: [
    "Meeting beitreten",
    "Link aus dem nächsten Kalendertermin öffnen",
    { provider: ["Dienst (optional)", { "": "Egal", meet: "Google Meet", zoom: "Zoom", teams: "Teams" }] },
  ],
  ringer: [
    "Klingelmodus",
    "Ton, Vibration oder lautlos",
    {
      mode: [
        "Modus",
        { normal: "Ton", vibrate: "Vibration", silent: "Lautlos" },
      ],
    },
  ],
  clipboard: [
    "Zwischenablage",
    "Text kopieren",
    { text: ["Text", "area"] },
  ],
  whatsapp: [
    "WhatsApp",
    "Nachricht als Entwurf öffnen",
    { number: "Nummer (optional)", text: ["Nachricht", "area"] },
  ],
  torch: [
    "Taschenlampe",
    "Blitz am Gerät schalten",
    { on: ["Zustand", { true: "An", false: "Aus" }] },
  ],
  camera: ["Kamera", "Foto-Modus der Kamera-App"],
  video: ["Video", "Video-Modus der Kamera-App"],
  settings: [
    "Systemeinstellungen",
    "Android-Menü öffnen",
    {
      panel: [
        "Bereich",
        {
          wifi: "WLAN",
          internet: "Internet",
          bluetooth: "Bluetooth",
          location: "Standort",
          sound: "Ton",
          display: "Anzeige",
          battery: "Akku",
          status: "Gerätezustand",
          nfc: "NFC",
          airplane: "Flugmodus",
          notifications: "Benachrichtigungen",
          system: "System",
        },
      ],
    },
  ],
  launch: ["App öffnen", "Nach Name", { name: "Name" }],
  app: ["App öffnen", "Nach Auswahl", { package: "Paket" }],
  apps: ["Sichtbare Apps", "Liste mit Paketnamen"],
};
const serviceActions = {
  mail_read: [
    "Posteingang lesen",
    "IMAP · letzte 100 Nachrichten",
    {
      filter: "Absender oder Betreff (optional)",
      limit: ["Anzahl (1–15)", "number", 5],
    },
  ],
  mail_send: [
    "E-Mail senden",
    "SMTP · nur nach Freigabe",
    {
      to: ["Empfänger", "email"],
      subject: "Betreff",
      body: ["Nachricht", "area"],
    },
  ],
  home_read: ["Gerätestatus", "Home Assistant", { filter: "Name (optional)" }],
  home_call: [
    "Dienst aufrufen",
    "Home Assistant · nur nach Freigabe",
    {
      entity: "Entität",
      service: "Dienst (z. B. light.turn_on)",
      data: ["Parameter als JSON", "area", "{}"],
    },
  ],
  knowledge: [
    "Wissen finden",
    "Dokumente und Erinnerungen",
    { query: "Suchbegriff" },
  ],
  web: [
    "Wetter",
    "PLZ über Zippopotam.us, Vorhersage über Open-Meteo",
    {
      weather: "Ort oder deutsche PLZ",
      day: ["Datum", { 0: "Heute", 1: "Morgen", 2: "Übermorgen" }],
    },
  ],
};
