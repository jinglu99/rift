const path = require("path");

module.exports = {
  expo: {
    name: "Rift 原型 C",
    slug: "rift-proto-c",
    version: "0.0.0",
    orientation: "portrait",
    android: { package: "wang.jinglu.rift.protoc" },
    plugins: [
      [
        "expo-build-properties",
        { android: { extraMavenRepos: [path.join(__dirname, "modules/mobilenet/android/libs/repo")] } },
      ],
    ],
  },
};
