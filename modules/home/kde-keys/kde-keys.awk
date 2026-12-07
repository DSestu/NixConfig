# kglobalshortcutsrc -> "mine<TAB>keys<TAB>description<TAB>component", one row per
# bound action; mine is 1 when the key differs from the KDE default.
# Values are "current,default,description", escaped twice: KConfig (\\ \t \s) and,
# inside that, the shortcut list (\, for a literal comma, \\ for a backslash).
function kconfig_unescape(s,   out, i, c, n) {
  out = ""
  for (i = 1; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (c == "\\" && i < length(s)) {
      n = substr(s, ++i, 1)
      c = (n == "t") ? "\t" : (n == "s") ? " " : (n == "n") ? " " : n
    }
    out = out c
  }
  return out
}
function split_fields(s, f,   i, c, k) {
  k = 1; f[1] = ""; f[2] = ""; f[3] = ""
  for (i = 1; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (c == "\\" && i < length(s)) { f[k] = f[k] substr(s, ++i, 1); continue }
    if (c == "," && k < 3) { f[++k] = ""; continue }
    f[k] = f[k] c
  }
}
/^\[/ { comp = $0; gsub(/^\[|\]$/, "", comp); gsub(/\]\[/, "/", comp)
        sub(/^services\//, "", comp); sub(/\.desktop$/, "", comp); next }
/^_k_friendly_name=/ { next }
/=/ {
  split_fields(kconfig_unescape(substr($0, index($0, "=") + 1)), f)
  if (f[1] == "" || f[1] == "none") next
  cur = f[1]; def = f[2]; gsub(/\t/, " · ", cur); gsub(/\t/, " · ", def)
  printf "%s\t%s\t%s\t%s\n", (cur != def ? 1 : 0), cur, f[3], comp
}
