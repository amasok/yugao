package app

import "github.com/amasok/yugao/internal/i18n"

// The texts of taking the base GitHub changed as the change's (#367,
// openspec/changes/stacked-prs design-base.md 4 章).
var (
	tAlignSame         = i18n.New("base は GitHub と合っています", "the base is the same as on GitHub")
	tAlignUnverified   = i18n.New("PR の結び付きを確かめられないので、base を合わせられません。閉じて (概要の X)、新しい base で始め直します", "the link to the PR cannot be verified, so the base cannot be aligned; close the change (X on the overview) and start again on the new base")
	tAlignUnregistered = i18n.New("このリポジトリの owner/name を登録と照らせないので、base を合わせられません。閉じて (概要の X)、新しい base で始め直します", "this repository's owner/name cannot be checked against its registration, so the base cannot be aligned; close the change (X on the overview) and start again on the new base")
	tAlignOtherPR      = i18n.New("GitHub の PR が、結び付けたものと違います。閉じて (概要の X)、始め直します", "the pull request on GitHub is not the one linked; close the change (X on the overview) and start again")
	tAlignBadBase      = i18n.New("GitHub の新しい base の名前を、ブランチとして使えません", "the new base on GitHub has a name that cannot be used as a branch")
	tAlignNoBase       = i18n.New("新しい base (%s) が手元にありません。git fetch してから、もう一度 b を押します", "the new base (%s) is not here; run git fetch, then press b again")
	tAlignNoBaseTheirs = i18n.New("新しい base のコミットが手元にありません: %s", "the new base's commit is not here: %s")
	tAlignDropped      = i18n.New("base を合わせたので、前の base で作った承認は使いません", "the base was aligned: the approval made on the earlier base is not used")
	tAlignUnfinished   = i18n.New("送り出しの途中か、保留・失敗の操作があります。送り終えるか、x で捨ててから合わせます", "an operation is being sent, held or failed; finish sending it, or discard it with x, before aligning")
)
