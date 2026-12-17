"""Patched copies of Go modules, for bugs that are not fixed upstream yet: used by build.py.

They are not in go.mod, because a replace directive there would break "go install ...@latest". So a plain "go build" uses
the original modules.

Run it to get the go.mod for a build by hand: go build -modfile=$(python3 scripts/patched.py) ./cmd/runtree-tui"""
import os
import shutil
import subprocess as sp
import sys

DIR = os.path.abspath(os.path.join(__file__, os.pardir, os.pardir))

# module path: the patch in scripts/patches
PATCHES = {"github.com/charmbracelet/ultraviolet": "ultraviolet.diff"}


def patched_modfile():
	"""Creates dist/patched/ with the patched modules and a go.mod that uses them, and returns the path of the go.mod (for
	go build -modfile). Raises an exception when a patch does not apply, e.g. to a new version of the module."""
	pdir = os.path.join(DIR, "dist", "patched")
	shutil.rmtree(pdir, ignore_errors=True)
	os.makedirs(pdir)
	modfile = os.path.join(pdir, "go.mod")
	shutil.copyfile(os.path.join(DIR, "go.mod"), modfile)
	shutil.copyfile(os.path.join(DIR, "go.sum"), os.path.join(pdir, "go.sum"))
	for module, patch in PATCHES.items():
		sp.check_call(["go", "mod", "download", module], cwd=DIR)
		src = sp.check_output(["go", "list", "-m", "-f", "{{.Dir}}", module], cwd=DIR).decode("utf-8").strip()
		dst = os.path.join(pdir, os.path.basename(module))
		# the module cache is read-only: copy without the permissions (shutil.copytree keeps those of the directories)
		for root, _, files in os.walk(src):
			to = os.path.join(dst, os.path.relpath(root, src))
			os.makedirs(to, exist_ok=True)
			for name in files:
				shutil.copyfile(os.path.join(root, name), os.path.join(to, name))
		# without the ceiling, git finds the repository of runtree, and silently skips the files that are not in it
		env = dict(os.environ, GIT_CEILING_DIRECTORIES=pdir)
		sp.check_call(["git", "apply", os.path.join(DIR, "scripts", "patches", patch)], cwd=dst, env=env)
		# relative to the go.mod of runtree, not to this one
		sp.check_call(["go", "mod", "edit", f"-replace={module}=./dist/patched/{os.path.basename(module)}", modfile], cwd=DIR)
	return modfile


if __name__ == "__main__":
	sys.stdout.write(patched_modfile() + "\n")
