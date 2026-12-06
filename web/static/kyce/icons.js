const icons = {
  pause: "M8 5v14M16 5v14",
  play: "M7 4l13 8-13 8z",
  prev: "M18 5L9 12l9 7zM6 5v14",
  next: "M6 5l9 7-9 7zM18 5v14",
  left: "M15 5l-7 7 7 7",
  back: "M9 14 4 9l5-5M4 9h10a6 6 0 0 1 6 6v5",
  pin: "M12 21s-7-6.2-7-11.5a7 7 0 0 1 14 0C19 14.8 12 21 12 21zM12 7a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5z",
  fuel: "M4 21V5a2 2 0 0 1 2-2h6a2 2 0 0 1 2 2v16M3 21h12M6 8h6M14 10h2a2 2 0 0 1 2 2v4a1.5 1.5 0 0 0 3 0V8l-3-3",
  clock: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM12 7v5l3 2",
  sun: "M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4",
  menu: "M4 8h16M4 16h10",
  sidebar: "M5 4h14a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2zM9 4v16",
  phone: "M8 2h8a2 2 0 0 1 2 2v16a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2zM11 18h2",
  more: "M7 4a3 3 0 1 0 .01 0M17 4a3 3 0 1 0 .01 0M7 14a3 3 0 1 0 .01 0M17 14a3 3 0 1 0 .01 0",
  gear: "M10 3h4l.7 2.2 1.9 1.1 2.3-.5 2 3.4-1.6 1.8v2l1.6 1.8-2 3.4-2.3-.5-1.9 1.1L14 21h-4l-.7-2.2-1.9-1.1-2.3.5-2-3.4L4.7 13v-2L3.1 9.2l2-3.4 2.3.5 1.9-1.1zM12 9a3 3 0 1 0 .01 0",
  chat: "M6 18h11a4 4 0 0 0 4-4V7a4 4 0 0 0-4-4H7a4 4 0 0 0-4 4v14z",
  team: "M9 3a4 4 0 1 0 .01 0M2 21v-1a5 5 0 0 1 5-5h4a5 5 0 0 1 5 5v1M16 3.2a4 4 0 0 1 0 7.6M18 15.2a5 5 0 0 1 4 4.8v1",
  tools: "M3 9h18v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1zM8 9V6a1 1 0 0 1 1-1h6a1 1 0 0 1 1 1v3M3 13.5h18M10 12.5v2.5h4v-2.5",
  globe: "M12 3a9 9 0 1 0 .01 0M3.5 9h17M3.5 15h17M12 3c2.4 2.5 3.6 5.5 3.6 9s-1.2 6.5-3.6 9c-2.4-2.5-3.6-5.5-3.6-9s1.2-6.5 3.6-9z",
  book: "M2 4.5h6a4 4 0 0 1 4 4V21a3 3 0 0 0-3-3H2zM22 4.5h-6a4 4 0 0 0-4 4V21a3 3 0 0 1 3-3h7z",
  jobs: "M10 6h11M10 12h11M10 18h11M3 6l1.5 1.5L7 5M3 12l1.5 1.5L7 11M3 18l1.5 1.5L7 17",
  settings:
    "M3 7h4m4 0h10M9 5a2 2 0 1 0 .01 0M3 17h10m4 0h4m-6-2a2 2 0 1 0 .01 0",
  edit: "M13 6l5 5 M4 15L16 3q1-1 2 0l3 3q1 1 0 2L9 20l-6 1z",
  plus: "M4 12h16m-8-8v16",
  x: "M6 6l12 12m0-12L6 18",
  up: "M12 20V4m-7 7 7-7 7 7",
  wave: "M4 10v4m4-8v12m4-15v18m4-14v10m4-7v4",
  next: "M9 5l7 7-7 7",
  down: "M6 9l6 6 6-6",
  stop: "M6 6h12v12H6z",
  check: "M4 12l5 5L20 6",
  download: "M12 3v12m-5-5 5 5 5-5M4 16v4h16v-4",
  model: "M12 2 3 7v10l9 5 9-5V7zM3 7l9 5 9-5m-9 5v10",
  link: "M10 14l4-4M8 10l-3 3a4 4 0 0 0 6 6l3-3m-4-8 3-3a4 4 0 0 1 6 6l-3 3",
  search: "M10 3a7 7 0 1 0 .01 0M15 15l6 6",
  camera: "M3 7h4l2-3h6l2 3h4v13H3z M12 10a3.5 3.5 0 1 0 .01 0",
  lock: "M5 10h14v11H5zM8 10V7a4 4 0 0 1 8 0v3m-4 5v2",
  star: "M12 3l3 6 6 1-4.5 4.5 1 6L12 17l-5.5 3.5 1-6L3 10l6-1z",
  folder: "M3 6a1 1 0 0 1 1-1h5l2 2h9a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1z",
  dots: "M5 12h.5M12 12h.5M19 12h.5",
  moon: "M20 14A9 9 0 0 1 10 3 9 9 0 1 0 20 14Z",
  file: "M6 3h8l5 5v13H6zM14 3v5h5M9 13h7m-7 4h5",
  bell: "M5 16l1-7a6 6 0 1 1 12 0l1 7 1 2H4zM10 21h4",
  home: "M3 11l9-8 9 8m-16-1v10h14V10M10 20v-6h4v6",
  person: "M12 3a4 4 0 1 0 .01 0M4 21a8 8 0 0 1 16 0",
  mail: "M3 5h18v14H3zM3 6l9 7 9-7",
  speak: "M4 9h4l5-4v14l-5-4H4zM17 9q3 3 0 6m2-10q6 7 0 14",
  photo: "M3 4h18v16H3zM4 18l7-7 9 9M16 8h.2",
  copy: "M8 8h12v12H8zM4 15V4h11",
};
function glyph(k) {
  const ns = "http://www.w3.org/2000/svg",
    s = document.createElementNS(ns, "svg");
  s.setAttribute("viewBox", "0 0 24 24");
  s.setAttribute("aria-hidden", "true");
  const p = document.createElementNS(ns, "path");
  p.setAttribute("d", icons[k]);
  s.append(p);
  return s;
}
