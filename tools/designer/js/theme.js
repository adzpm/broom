// The Bristle theme of broom (internal/ui), for the screen designer.
// Written by `go test ./tools/designer -update`; do not edit by hand.
window.BROOM_THEME = {
  "big": [
    "█▀█ ▀█  ▀▀█ ▀▀█ █ █ █▀▀ █▀▀ ▀▀█ █▀█ █▀█",
    "█ █  █  █▀▀  ▀█ ▀▀█ ▀▀█ █▀█   █ █▀█ ▀▀█",
    "▀▀▀ ▀▀▀ ▀▀▀ ▀▀▀   ▀ ▀▀▀ ▀▀▀   ▀ ▀▀▀ ▀▀▀"
  ],
  "bigMarks": {
    ",": [
      " ",
      " ",
      "▜"
    ],
    ".": [
      " ",
      " ",
      "▀"
    ]
  },
  "dark": {
    "colors": {
      "bad": "#FF7A70",
      "ember": "#FF6B35",
      "faint": "#3E3833",
      "lime": "#C5E063",
      "muted": "#A0978C",
      "saffron": "#FFB627",
      "text": "#F3EEE7",
      "warn": "#FFB627"
    },
    "ramp": [
      "#FF6B35",
      "#FF6E34",
      "#FF7034",
      "#FF7334",
      "#FF7634",
      "#FF7933",
      "#FF7B33",
      "#FF7E33",
      "#FF8032",
      "#FF8332",
      "#FF8532",
      "#FF8831",
      "#FF8A31",
      "#FF8D31",
      "#FF8F30",
      "#FF9230",
      "#FF942F",
      "#FF962F",
      "#FF992E",
      "#FF9B2E",
      "#FF9D2D",
      "#FFA02D",
      "#FFA22C",
      "#FFA42C",
      "#FFA72B",
      "#FFA92B",
      "#FFAB2A",
      "#FFAD29",
      "#FFB029",
      "#FFB228",
      "#FFB427",
      "#FFB627",
      "#FFB627",
      "#FEB829",
      "#FCB92C",
      "#FBBB2E",
      "#F9BC30",
      "#F8BE32",
      "#F6BF34",
      "#F4C037",
      "#F3C239",
      "#F1C33B",
      "#EFC53D",
      "#EEC63F",
      "#ECC741",
      "#EAC942",
      "#E8CA44",
      "#E6CC46",
      "#E5CD48",
      "#E3CE4A",
      "#E1D04C",
      "#DFD14E",
      "#DDD250",
      "#DBD451",
      "#D9D553",
      "#D7D655",
      "#D5D757",
      "#D3D958",
      "#D1DA5A",
      "#CEDB5C",
      "#CCDD5E",
      "#CADE5F",
      "#C8DF61",
      "#C5E063"
    ]
  },
  "light": {
    "colors": {
      "bad": "#B91C1C",
      "ember": "#C2410C",
      "faint": "#D6CFC6",
      "lime": "#4D7C0F",
      "muted": "#6B6258",
      "saffron": "#B45309",
      "text": "#1F1B16",
      "warn": "#9A3412"
    },
    "ramp": [
      "#C2410C",
      "#C2410B",
      "#C1420B",
      "#C1430B",
      "#C0430B",
      "#C0440B",
      "#C0450B",
      "#BF450B",
      "#BF460B",
      "#BE470B",
      "#BE470B",
      "#BD480A",
      "#BD480A",
      "#BC490A",
      "#BC4A0A",
      "#BC4A0A",
      "#BB4B0A",
      "#BB4B0A",
      "#BA4C0A",
      "#BA4C0A",
      "#B94D0A",
      "#B94E0A",
      "#B84E09",
      "#B84F09",
      "#B74F09",
      "#B75009",
      "#B75009",
      "#B65109",
      "#B65109",
      "#B55209",
      "#B55209",
      "#B45309",
      "#B45309",
      "#B15508",
      "#AF5708",
      "#AC5908",
      "#A95B08",
      "#A65D08",
      "#A35E09",
      "#A16009",
      "#9E6209",
      "#9B6309",
      "#986509",
      "#956609",
      "#926809",
      "#8F6909",
      "#8C6A0A",
      "#896C0A",
      "#856D0A",
      "#826E0A",
      "#7F6F0A",
      "#7C700B",
      "#78720B",
      "#75730B",
      "#71740C",
      "#6E750C",
      "#6A760C",
      "#66770C",
      "#62780D",
      "#5E790D",
      "#5A790D",
      "#567A0E",
      "#527B0E",
      "#4D7C0F"
    ]
  },
  "pointer": "▶",
  "styles": {
    "accent": {
      "fg": "saffron",
      "bold": false,
      "note": "highlights"
    },
    "bad": {
      "fg": "bad",
      "bold": true,
      "note": "failed, no access"
    },
    "brand": {
      "fg": "ember",
      "bold": true,
      "note": "the application name"
    },
    "current": {
      "fg": "text",
      "bold": true,
      "note": "the row under the cursor, where not a band"
    },
    "faint": {
      "fg": "faint",
      "bold": false,
      "note": "tracks, rules, what is barely there"
    },
    "good": {
      "fg": "lime",
      "bold": false,
      "note": "safe, done"
    },
    "hot": {
      "fg": "ember",
      "bold": true,
      "note": "the strongest color of the brand"
    },
    "key": {
      "fg": "text",
      "bold": true,
      "note": "a key name in hints"
    },
    "muted": {
      "fg": "muted",
      "bold": false,
      "note": "secondary text"
    },
    "rule": {
      "fg": "faint",
      "bold": false,
      "note": "separator lines"
    },
    "text": {
      "fg": "text",
      "bold": false,
      "note": "ordinary text"
    },
    "title": {
      "fg": "text",
      "bold": true,
      "note": "headings"
    },
    "warn": {
      "fg": "warn",
      "bold": true,
      "note": "caution, in use"
    }
  },
  "tokens": [
    "text",
    "muted",
    "faint",
    "ember",
    "saffron",
    "lime",
    "warn",
    "bad"
  ]
};
