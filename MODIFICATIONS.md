# Modifications

This repository is a modified version of [ARTEX](https://github.com/BaaRai/ARTEX),
maintained for OleaObscura. It is based on ARTEX v0.7.3
(`13afe834033e8f46014b60936cf97fd27581476d`) and remains under the
[GNU Affero General Public License v3.0](LICENSE). The ARTEX authors and
contributors keep their copyright. OleaObscura is not affiliated with or endorsed
by them.

`main` holds unmodified upstream releases. `oleaobscura` holds the changes below.

| Date | Change |
| --- | --- |
| 2027-01-01 | OleaObscura theme, fonts, logo and product name in the web UI; license and source notice on the sign-in, setup and main pages |

The OleaObscura name and mark are not licensed under the AGPL. The bundled fonts
are under the SIL Open Font License 1.1 (`web/src/brand/fonts`).

Anyone who can use a running copy over a network must be able to get the source of
that exact version. The notice links to the `oleaobscura` branch. A deployment that
carries other changes must set `NEXT_PUBLIC_SOURCE_URL` at build time.
