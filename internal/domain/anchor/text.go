package anchor

import "github.com/amasok/yugao/internal/i18n"

// The errors of a position in the diff, in both languages (Issue #46).
var (
	tNotInDiff    = i18n.New("差分にないファイルです", "the file is not in the diff")
	tOutsideHunk  = i18n.New("差分の中の行だけにコメントできます", "only lines inside the diff can take a comment")
	tBadRange     = i18n.New("行の範囲が正しくありません (start_line は 1 以上で line 以下)", "the range of lines is not valid (start_line is 1 or more and not after line)")
	tBadSide      = i18n.New("side は LEFT か RIGHT です", "side is LEFT or RIGHT")
	tDiffTooLarge = i18n.New("差分が大きすぎるので読みません (16 MiB・20 万行まで)。git diff で見てください", "the diff is too large to read (up to 16 MiB and 200,000 lines); see it with git diff")
)
