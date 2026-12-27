package hashindex

import "testing"

func TestTagInReadsSubtitleTags(t *testing.T) {
	for _, tag := range []string{"#sub_tm_m_603_fa_s9", "#sub_tm_tv_1_2_3_fil_mt_s0", "#tm_m_603_en_fa"} {
		if got := tagIn("Title\n" + tag); got != tag {
			t.Errorf("%s: got %q", tag, got)
		}
	}
}
