# Sourced by nono/sandbox.sh and scripts/nagent: extra directories the
# sandbox may read but not write.
#
# The list comes from $NONO_READ_DIRS (colon-separated, like PATH) if it is
# set, or else from ~/.config/thoughttree/read-dirs ($XDG_CONFIG_HOME if set):
# one directory per line, ~ and $HOME expanded, # starts a comment. See
# nono/read-dirs.example.
#
# The file lies outside every sandbox grant on purpose: agents can neither
# read nor change it. Keep it there.
#
# read_dirs sets read_dirs (the existing directories, symlinks resolved) and
# appends "--read <dir>" for each to args. Missing directories are skipped
# with a warning on stderr: nono refuses paths that don't exist.
read_dirs() {
	local file="${XDG_CONFIG_HOME:-$HOME/.config}/thoughttree/read-dirs"
	local list=() line d
	if [ -n "${NONO_READ_DIRS:-}" ]; then
		IFS=: read -ra list <<<"$NONO_READ_DIRS"
	elif [ -f "$file" ]; then
		while IFS= read -r line || [ -n "$line" ]; do
			line=${line%%#*}
			# Trim surrounding blanks; blanks inside a path are kept.
			line=${line#"${line%%[![:space:]]*}"}
			line=${line%"${line##*[![:space:]]}"}
			[ -n "$line" ] && list+=("$line")
		done <"$file"
	fi
	read_dirs=()
	for d in "${list[@]}"; do
		[ -n "$d" ] || continue
		d=${d/#\~/$HOME}
		d=${d//\$HOME/$HOME}
		if [ -d "$d" ]; then
			# Landlock grants the target of a symlink, not the link.
			read_dirs+=("$(readlink -f "$d")")
		else
			echo "read-dirs: skipping $d: not a directory" >&2
		fi
	done
	for d in "${read_dirs[@]}"; do
		args+=(--read "$d")
	done
}
