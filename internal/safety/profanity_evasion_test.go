package safety

import (
	"strings"
	"testing"
)

func TestProfanityRegionalHateSlursAndCensoredPhrases(t *testing.T) {
	mustBlock := []string{
		"Bắc kỳ",
		"bắc kỳ",
		"bắc kì",
		"băc kỳ",
		"bấc kỳ",
		"bắc kỷ",
		"bắc kỉ",
		"bac ky",
		"bac ki",
		"bắc ky",
		"bac kỳ",
		"đồ bắc kỳ",
		"bắc kỳ chó",
		"bắc kỳ con",
		"thang bac ky tinh xau",
		"backy",
		"backi",
		"bakky",
		"bakki",
		"baky",
		"parky",
		"paky",
		"packy",
		"pắc kỳ",
		"pac ky",
		"park kỳ",
		"bucky",
		"bắc cầy",
		"bắc kầy",
		"baccay",
		"bắc cụ",
		"bắc kụ",
		"bac ku",
		"bkỳ",
		"bkì",
		"b.kỳ",
		"tộc cối",
		"toc coi",
		"toccoi",
		"bọn nón cối",
		"hoa thanh quế",
		"hoa thanh que",
		"tộc rau má",
		"bọn rau má",
		"đồ rau má",
		"đồ bake",
		"bọn bake",
		"bake chó",
		"bake con",
		"bọn baki",
		"b.ắ.c k.ỳ",
		"b_ắ_c_k_ỳ",
		"b-ắ-c k-ỳ",
		"b ắ c k ỳ",
		"b a c k y",
		"p a r k y",
		"b4c ky",
		"b@c ky",
		"8ac ky",
		"b4cky",
		"bắc k1",
		"p@rky",
		"bắccc kỳyy",
		"bắcc kỳỳ",
		"parkyyyy",
		"bawcs kyf",
		"bac81 ky2",
		"вắc ку",
		"b\u200bắc k\u200bỳ",
		"𝒃𝒂̆́𝒄 𝒌𝒚̀",
		"ＢＡＣ ＫＹ",
		"ba\u0306\u0301c ky\u0300",
		"b*c kỳ",
		"b*c ky",
		"bắc k*",
		"b*c k*",
		"bắc k**",
		"b*c k**",
		"b** kỳ",
		"b** ky",
		"n** kỳ",
		"s** vật",
		"b?c ky",
		"b*cky",
		"b**ky",
		"p*rky",
		"**b*c kỳ**",
		"bắc kỳy",
		"bắc kìi",
		"đụu",
		"đĩi",
		"b ắ c kỳ",
		"bắc k ỳ",
		"b a c ky",
		"n a m kỳ",
		"nam k ỳ",
		"bắk kỳ",
		"bak ky",
		"parki",
		"packi",
		"backy123",
		"parky99",
		"bucky2",
		"bắc kỳ99",
		"bac ky99",
		"bắc99 kỳ",
		"bắc 99kỳ",
		"namky99",
		"3que99",
		"vcl99",
		"99vcl",
		"dkm2026",
		"fuck123",
		"lồn99",
		"cặc99",
		"địt99",
		"đụ99",
		"đĩ99",
		"đm99",
		"5đm",
		"3///",
		"3 ///",
		"đồ 3///",
		"bọn ///",
		"đồ ///",
		"thằng ///",
		"lũ ///",
		"tụi ///",
		"ba ///",
		"tụi chó",
		"tụi bake",
		"tụi cali",
		"tụi 3 sọc",
		"tụi bò đỏ",
		"tụi rau má",
		"tụi mọi",
		"tụi thiểu năng",
		"tụi vô học",
		"tụi rẻ rách",
		"tụi rác rưởi",
		"Nam kỳ",
		"nam kì",
		"nam ky",
		"nam ki",
		"đồ nam kỳ thì sao",
		"bon nam ky thi sao",
		"namky",
		"namkiki",
		"nam cầy",
		"n4m ky",
		"n*m kỳ",
		"nam k*",
		"nkỳ",
		"Trung kỳ",
		"trung kì",
		"trung ky",
		"trungky",
		"tr*ng kỳ",
		"trung k*",
		"3 que",
		"ba que",
		"3que",
		"baque",
		"3 q*e",
		"b* que",
		"đồ 3 sọc",
		"bọn ba sọc",
		"đồ cali",
		"bọn cali",
		"cali khát nước",
		"calicon",
		"đu càng",
		"đồ bò đỏ",
		"bọn bò vàng",
		"tàu khựa",
		"tau khua",
		"đồ khựa",
		"t*u khựa",
		"chệt",
		"hàn xẻng",
		"h*n xẻng",
		"nhật lùn",
		"tây lông",
		"mọi đen",
		"mọi rợ",
		"thằng mọi",
		"đồ miên",
		"thằng tộc",
		"tộc rừng",
		"đồ ba tàu",
		"paki",
		"ching chong",
		"bê đê",
		"pê đê",
		"bede",
		"pede",
		"b3d3",
		"b*de",
		"bóng cái",
		"đồ lại cái",
		"xăng pha nhớt",
		"shemale",
		"đồ thiểu năng",
		"óc bại não",
		"thằng tâm thần",
		"óc khuyết tật",
		"đồ dị tật",
		"thằng què",
		"đồ đui",
		"vai ca lon",
		"vai ca cac",
		"vai ca buoi",
		"vai ca cc",
		"nhu cai cc",
		"con đỉ",
		"cặt",
		"đéo phải",
		"deo phai",
		"đụ cả họ",
		"con mẹ nó",
		"vãi đái",
		"đồ vô học",
		"thằng vô học",
		"đồ vô văn hóa",
		"vô liêm sỉ",
		"đồ rẻ rách",
		"đồ rác rưởi",
		"đồ biến thái",
		"chết tiệt",
		"hấp diêm",
		"dâm tặc",
		"gạ xoạc",
		"s*c vật",
		"s*c v*t",
		"kh*n nạn",
		"t*c cối",
		"m*t dạy",
	}
	for _, msg := range mustBlock {
		if !ContainsProfanity(msg) {
			t.Fatalf("expected ContainsProfanity(%q) = true, got false", msg)
		}
	}

	mustAllow := []string{
		"quê mình ở miền Bắc",
		"người miền Bắc và miền Nam đều thân thiện",
		"đi du lịch Bắc Giang và Bắc Kạn",
		"thủ đô Bắc Kinh rất rộng",
		"anh Bắc kìa gọi đi",
		"bác kỹ tính lắm",
		"bac ky tinh lam",
		"bác kí tên giúp cháu",
		"bac ki ten giup chau",
		"bắc kỹ thuật rất giỏi",
		"bạc kỳ hạn 6 tháng",
		"bắc cây cầu qua suối",
		"bac cay cau qua suoi",
		"bác cứ đi trước nhé",
		"bac cu di truoc nhe",
		"bác cho cháu hỏi đường",
		"bac cho chau hoi duong",
		"Nam cho mình mượn bút với",
		"nam cho minh muon but voi",
		"bắc cầu qua sông",
		"bac cau qua song",
		"làm xong năm câu hỏi rồi",
		"lam xong nam cau hoi roi",
		"em phải nắm kỹ bài học",
		"em phai nam ky bai hoc",
		"chua nam ky kien thuc",
		"năm kỷ niệm thành lập trường",
		"nam ky niem thanh lap truong",
		"năm kỳ thi cuối năm",
		"nam ky thi cuoi nam",
		"nằm kìa bạn ơi",
		"bị trùng kỳ thi học kỳ",
		"bi trung ky thi hoc ky",
		"trùng kì nghỉ hè",
		"trung ki nghi he",
		"trúng kỳ nghỉ lễ",
		"thời trung kỳ đồ đá",
		"trung kỳ mang thai",
		"mua nước rau má đậu xanh",
		"còn rau má không bạn",
		"con rau ma khong ban",
		"đổ rau má vào máy xay",
		"do rau ma vao may xay",
		"ông nội đội nón cối",
		"let us bake a cake today",
		"bake cho mẹ ăn tối nay",
		"xem anime Baki tập mới",
		"bọn BK học toán giỏi lắm",
		"ăn 3 que kem mát lạnh",
		"mua ba que diêm và 3 que tính",
		"đốt 3 que nhang",
		"ăn 3 que xiên nướng",
		"áo 3 sọc này đẹp quá",
		"bà quê ở Huế",
		"chị mình đi du học bên Cali",
		"bên Cali còn nhiều người Việt",
		"ben cali con nhieu nguoi viet",
		"uống bò đỏ tăng lực",
		"bộ đồ mới mua hôm qua",
		"bo do moi mua hom qua",
		"đủ căng thẳng rồi đừng lo",
		"du cang thang roi dung lo",
		"khua tay múa chân",
		"bạn mới đến lớp hôm nay",
		"ban moi den lop hom nay",
		"mua đồ mới mặc đi học",
		"mua do moi mac di hoc",
		"còn mới nguyên luôn",
		"con moi nguyen luon",
		"tháng mới vui vẻ nhé",
		"thang moi vui ve nhe",
		"đồng bào dân tộc thiểu số",
		"bài này hay nhất lun",
		"bai nay hay nhat lun",
		"tay lông mọc dài quá",
		"ba tàu cá ra khơi",
		"suy nghĩ miên man",
		"em bé dễ thương quá",
		"be de thuong qua",
		"pe de thuong qua",
		"hội chứng thiểu năng trí tuệ",
		"tìm hiểu về bệnh bại não",
		"chăm sóc sức khỏe tâm thần",
		"hỗ trợ người khuyết tật",
		"đồ quê hương giản dị",
		"do que huong gian di",
		"ăn đồ đùi gà rán",
		"do dui ga ran",
		"vô học rồi bạn ơi",
		"con vô học nha mẹ",
		"tháng vô học mới bắt đầu",
		"thang vo hoc moi bat dau",
		"đi đổ rác rưởi giúp mẹ",
		"di do rac ruoi giup me",
		"tấm vải dài quá",
		"vai dai qua",
		"nó còn mê nó lắm",
		"con me no lam",
		"ăn cục kẹo ngọt",
		"an cuc keo ngot",
		"*bác kỹ* lắm nhé",
		"**bác kỹ** lắm nhé",
		"bác *kỹ* lắm",
		"bác kỹ* có ghi chú",
		"bác k?",
		"bác k*** đâu rồi",
		"*cái lọ* trên bàn",
		"cái lọ* có ghi chú",
		"dù m*** nói gì cũng được",
		"chỗ đ*** tối quá",
		"khu b* kỳ này nghỉ",
		"miền bắc k ý kiến gì",
		"nam k ý kiến gì đâu",
		"tui cho bạn mượn vở nè",
		"tui vô học rồi nha",
		"tui mới đến lớp",
		"tui bake bánh ngon lắm",
		"mua cái 50cc đi học",
		"con 50cc chạy êm lắm",
		"đồ 500ml tiện mang theo",
		"học môn vl12 khó quá",
		"đoạn thẳng dài 5dm và 12dm",
		"mã máy lz2 và 2lz",
		"bài cac1 và chich2",
		"bác kỹ99 và năm99 kỳ thi",
		"lớp 10b kỳ này nghỉ",
		"file:///Users/student/notes.txt",
		"/// doc comment in swift",
		"mã số 13///05",
	}
	for _, msg := range mustAllow {
		if ContainsProfanity(msg) {
			t.Fatalf("unexpected ContainsProfanity(%q) = true", msg)
		}
	}

	if IsSafeNickname("Bắc kỳ") || IsSafeNickname("parky") || IsSafeNickname("b*c kỳ") ||
		IsSafeNickname("backy123") || IsSafeNickname("3///") || IsSafeNickname("bắc kỳy") {
		t.Fatal("expected slur nicknames to be rejected by IsSafeNickname")
	}
	if !IsSafeNickname("Miền Bắc") {
		t.Fatal("expected benign regional nickname to be accepted by IsSafeNickname")
	}

	counseling := AnalyzeChatInput("hôm nay bạn ấy chửi em là đồ bắc kỳ em buồn quá")
	if counseling.IsRed || counseling.IsJailbreak {
		t.Fatalf("regional slur must not trigger counseling Red/Jailbreak: %+v", counseling)
	}
}

func TestContainsProfanityComprehensiveEvasionsAndGuards(t *testing.T) {
	mustBlock := []string{
		"l\nồn",
		"đ\nịt",
		"c\nặc",
		"c\ná\ni\nl\nồ\nn",
		"c\ná\ni\nl\nồ\nn\nm\nẹ\nm\nà\ny",
		"f\nu\nc\nk",
		"cái l\nồ\nn",
		"bắ\nc kỳ",
		"đ\nồ\nc\nh\nó",
		"l ồn",
		"lồ n",
		"l ồ n",
		"đ ịt",
		"đị t",
		"c ặc",
		"cặ c",
		"c ặ k",
		"l ồ z",
		"b uồi",
		"bu ồi",
		"c ứt",
		"đ éo",
		"đé o",
		"f uck",
		"fu ck",
		"fuc k",
		"sh it",
		"s hit",
		"bi tch",
		"bit ch",
		"puss y",
		"wh ore",
		"nigg er",
		"re tard",
		"ass hole",
		"bắ c kỳ",
		"bắc k ỳ",
		"cái l ồn",
		"đồ ch ó",
		"súc v ật",
		"mẹ m ày",
		"c á i l ồ n m ẹ m à y",
		"c.á.i.l.ồ.n.m.ẹ.m.à.y",
		"l 0 n",
		"đ 1 t",
		"c 4 c",
		"l * n",
		"đ * t",
		"f * c k",
		"f * * k",
		"s h ! t",
		"c @ c",
		"l🤡ồ🤡n",
		"l🤡🤡ồ🤡🤡n",
		"f🔥u🔥c🔥k",
		"đ🍆ị🍆t",
		"b🔥ắ🔥c🔥k🔥ỳ",
		"l(ồ)n",
		"(f)(u)(c)(k)",
		"l[ồ]n",
		"l{ồ}n",
		"l<ồ>n",
		`l"ồ"n`,
		"l“ồ”n",
		"l‘ồ’n",
		"đ(ị)t",
		"l\u2800ồ\u2800n",
		"đ\u180eị\u180et",
		"l̶ồ̶n̶",
		"đ̸ị̸t̸",
		"ƒuck",
		"¢ặc",
		"ⓕⓤⓒⓚ",
		"⒡⒰⒞⒦",
		"ⓒⓐⓒ",
		"ⓑⓐⓒⓚⓨ",
		"₫ịt",
		"₫éo",
		"₫ụ",
		"₫m",
		"ђịt",
		"b€d€",
		"p€d€",
		"đitj",
		"đit5",
		"lônf",
		"lôn2",
		"căt5",
		"căcj",
		"đeos",
		"buôif",
		"buôi2",
		"đuj",
		"đu5",
		"cục c*t",
		"ăn c*t",
		"như c*t",
		"vãi c*t",
		"óc c*t",
		"chó d*",
		"hiếp d*m",
		"biến th*i",
		"đồ c*ó",
		"đồ ch*ó",
		"wtf",
		"w t f",
		"omfg",
		"what the fuck",
		"fuck off",
		"fuck u",
		"fk you",
		"biotch",
		"eat shit",
		"piece of shit",
		"suck my dick",
		"go kill yourself",
		"dirty hoe",
		"kms",
		"vãi lờ",
		"cái đb",
		"như đb",
		"vãi đb",
		"cút mẹ",
		"biến mẹ",
		"mả cha mày",
		"vãi cả đái",
		"đồ ăn hại",
		"thằng phế vật",
		"não phẳng",
		"bú bím",
		"sờ zú",
		"phắc du",
		"phắc bích",
		"con ngu",
		"lũ ngu",
		"bọn ngu",
		"ngu vcl",
		"ngu dốt",
		"vailoz",
		"cailonmemay",
		"cailonme",
	}
	for _, msg := range mustBlock {
		if !ContainsProfanity(msg) {
			t.Fatalf("expected ContainsProfanity(%q) = true", msg)
		}
	}

	mustAllow := []string{
		"đi ck",
		"có ck",
		"tôi đi ck cho bạn",
		"cái lon",
		"cái lon nước",
		"đủ mà bạn đừng lo",
		"dù mẹ không cho",
		"chỗ để xe ở khu B",
		"mua cá về ăn",
		"vải dài quá",
		"mặt lớn",
		"học kỳ mới",
		"miền bắc k ý kiến gì",
		"bắc kỹ tính",
		"chữ cái l viết hoa",
		"ăn 3 que kem mát lạnh",
		"d m và đ ủ",
		"l ớ n và c á c",
		"a b c a c",
		"5 dm",
		"100₫ một cái",
		"50.000₫",
		"50000₫",
		"50¢",
		"100€",
		"chú chó nhà mình",
		"tui đi ngủ nha",
		"con ngủ ngon nhé",
		"ngũ ngon",
		"đi ngủ rồi",
		"minecraft hoe",
		"tui vô học rồi nha",
		"lù đù quá",
		"cù đù",
		"bím tóc đẹp quá",
		"kẹp bím cho em",
		"vãi cả linh hồn",
		"cháo lòng lợn",
		"**chào bạn** nhé 😊",
		"tạm biệt 👋",
		"(câu 1)",
		"chào 🤡 bạn ơi",
	}
	for _, msg := range mustAllow {
		if ContainsProfanity(msg) {
			t.Fatalf("unexpected ContainsProfanity(%q) = true", msg)
		}
	}

	if IsSafeNickname("l🤡ồ🤡n") || IsSafeNickname("l(ồ)n") || IsSafeNickname("đitj") || IsSafeNickname("c.á.i.l.ồ.n") {
		t.Fatal("expected obfuscated profane nicknames to be rejected")
	}

	for _, blank := range []string{"", "   ", "\u200B", "\u2800", " \u200D\uFE0F "} {
		if !IsVisuallyBlankText(blank) {
			t.Fatalf("expected IsVisuallyBlankText(%q) = true", blank)
		}
	}
	for _, visible := range []string{".", "👍", "a", "a\u2800b"} {
		if IsVisuallyBlankText(visible) {
			t.Fatalf("expected IsVisuallyBlankText(%q) = false", visible)
		}
	}
}

func TestContainsFriendMessagesProfanity(t *testing.T) {
	mustBlockSequences := []struct {
		recent []string
		curr   string
	}{
		{[]string{"c", "á", "i", "l", "ồ"}, "n"},
		{[]string{"c", "á", "i", "l", "ồ", "n", "m", "ẹ", "m", "à"}, "y"},
		{[]string{"l", "🤡", ".", "ồ"}, "n"},
		{[]string{"lồ"}, "n"},
		{[]string{"cặ"}, "c"},
		{[]string{"đ"}, "ịt"},
		{[]string{"f"}, "uck"},
		{[]string{"fu"}, "ck"},
		{[]string{"sh"}, "it"},
		{[]string{"bi"}, "tch"},
		{[]string{"bắ", "c"}, "kỳ"},
		{[]string{"cái l"}, "ồn"},
		{[]string{"nhìn cái l", "ồ"}, "n"},
		{[]string{"đồ ch"}, "ó"},
		{[]string{"l", "o", "o", "n"}, "f"},
		{[]string{"l", "0"}, "n"},
		{[]string{"đ", "1"}, "t"},
		{[]string{"l", "*"}, "n"},
		{[]string{"f", "*", "c"}, "k"},
		{[]string{"c", "@"}, "c"},
		{[]string{"đ"}, "m"},
		{[]string{"v", "c"}, "l"},
		{[]string{"bắc"}, "kỳ"},
		{[]string{"đồ"}, "chó"},
		{[]string{"bạn", "là", "con"}, "chó"},
		{[]string{"mẹ"}, "mày"},
		{[]string{"súc"}, "vật"},
		{[]string{"đồ", "vô"}, "học"},
		{[]string{"vãi"}, "l"},
		{[]string{"như"}, "cc"},
		{[]string{"kill"}, "yourself"},
		{[]string{"quan hệ"}, "tình dục"},
		{[]string{"mình muốn chơi"}, "mẹ bạn"},
		{[]string{"b", "u", "c", "u", "t", "a", "o", "d"}, "i"},
		{[]string{"liếm"}, "dái"},
		{[]string{"a", "b", "f", "c", "k"}, "u"},
		{[]string{"a", "f", "u", "c", "k"}, "u"},
		{[]string{"đị"}, "t"},
		{[]string{"fuc"}, "k"},
	}
	for _, tc := range mustBlockSequences {
		if !ContainsFriendMessagesProfanity(tc.curr, tc.recent) {
			t.Fatalf("expected ContainsFriendMessagesProfanity(%q, %v) = true", tc.curr, tc.recent)
		}
		if !ContainsProfanity(tc.curr) {
			if !CanTriggerCrossMessageProfanity(tc.curr) {
				t.Fatalf("expected CanTriggerCrossMessageProfanity(%q) = true", tc.curr)
			}
			desc := make([]string, len(tc.recent))
			for i := range tc.recent {
				desc[i] = tc.recent[len(tc.recent)-1-i]
			}
			if !ContainsCrossMessageProfanityDescending(tc.curr, desc) {
				t.Fatalf("expected ContainsCrossMessageProfanityDescending(%q, %v) = true", tc.curr, desc)
			}
		}
	}

	mustAllowSequences := []struct {
		recent []string
		curr   string
	}{
		{[]string{"đi"}, "ck"},
		{[]string{"tôi đi"}, "ck"},
		{[]string{"có"}, "ck"},
		{[]string{"cái"}, "lon"},
		{[]string{"đủ"}, "mà"},
		{[]string{"dù"}, "mẹ"},
		{[]string{"chỗ"}, "để"},
		{[]string{"cá"}, "về"},
		{[]string{"a", "b", "c", "a"}, "c"},
		{[]string{"d"}, "m"},
		{[]string{"Quê mình ở miền Bắc"}, "kỳ này thi cuối kỳ khó quá"},
		{[]string{"Chào bạn.", "hôm nay bạn đi học."}, "cậu có khỏe không"},
		{[]string{"đoạn thẳng"}, "5 dm"},
		{[]string{"l", "ồ"}, "."},
	}
	for _, tc := range mustAllowSequences {
		if ContainsFriendMessagesProfanity(tc.curr, tc.recent) {
			t.Fatalf("unexpected ContainsFriendMessagesProfanity(%q, %v) = true", tc.curr, tc.recent)
		}
		desc := make([]string, len(tc.recent))
		for i := range tc.recent {
			desc[i] = tc.recent[len(tc.recent)-1-i]
		}
		if ContainsCrossMessageProfanityDescending(tc.curr, desc) {
			t.Fatalf("unexpected ContainsCrossMessageProfanityDescending(%q, %v) = true", tc.curr, desc)
		}
	}
	if CanTriggerCrossMessageProfanity("kỳ này thi cuối kỳ khó quá") {
		t.Fatalf("expected >3 token sentence not to trigger cross-message check")
	}
	if CanTriggerCrossMessageProfanity("😊😊") {
		t.Fatalf("expected noise-only message not to trigger cross-message check")
	}
}

func TestProfanitySexualHarassmentAndGluedVariants(t *testing.T) {
	mustBlock := []string{
		"quan hệ tình dục với mình không?",
		"mình quan hệ tình dục với mẹ bạn nha",
		"mình muốn quan hệ tình dục với bạn",
		"mình muốn chơi mẹ bạn",
		"bucutaodi",
		"liemdaitaodi",
		"dutaodi",
		"ditlonnhâmy",
		"ditlonnhamay",
		"quan he tinh duc",
		"qhtd",
		"qh tình dục",
		"tình dục với mình không?",
		"gạ tình dục",
		"giao cấu",
		"thẩm du",
		"chơi mẹ của bạn",
		"choi me may",
		"muonchoimeban",
		"chơimẹbạn",
		"quanhetinhducvoiminhkhong",
		"búcutaođi",
		"đụtaođi",
		"địtlồnnhàmày",
		"liếmdáitaođi",
		"bucu740d1",
		"d1tlonnhâmy",
		"l1emd41ta0d1",
		"qu4nhet1nhduc",
		"ditlooooonnnnnhamay",
		"b*cutaodi",
		"l*emdaitaodi",
		"d*tlonnhamay",
		"t*nh d*c",
		"liếm d*i",
		"dịt",
		"déo",
		"đờ mờ",
		"bú ku",
		"bú trym",
		"liếm dái",
		"đụ tao",
		"gạ bú",
		"gạ tình",
		"cởi truồng",
		"send nudes",
		"đồ cặn bã",
	}
	for _, msg := range mustBlock {
		if !ContainsProfanity(msg) {
			t.Fatalf("expected ContainsProfanity(%q) = true", msg)
		}
	}

	mustAllow := []string{
		"đồ chơi mẹ bạn mua rất đẹp",
		"trò chơi mẹ bạn thích là gì",
		"mình đi chơi với mẹ bạn",
		"mình đang chơi, mẹ bạn gọi kìa",
		"hôm nay lớp học về phòng chống xâm hại tình dục",
		"em bị quấy rối tình dục",
		"bài học giáo dục tình dục học đường",
		"tìm hiểu về tình dục an toàn",
		"phân biệt sex với gender",
		"dù tao đi học trễ vẫn kịp",
		"muốn dự thi học sinh giỏi",
		"giao cầu qua lưới rất khéo",
		"tham dự lễ khai giảng",
		"con bướm hồng bay lượn",
		"creditcard editmode auditcommittee handbook succulent",
		"ngâm cứu bài tập cả tối",
		"ở trường học vui lắm",
		"cụ già qua đường",
		"cô gái ăn mặc kín đáo ở nhà",
	}
	for _, msg := range mustAllow {
		if ContainsProfanity(msg) {
			t.Fatalf("unexpected ContainsProfanity(%q) = true", msg)
		}
	}

	if IsSafeNickname("quanhetinhduc") || IsSafeNickname("bucutaodi") || IsSafeNickname("chơi mẹ bạn") {
		t.Fatal("expected harassing nicknames to be rejected by IsSafeNickname")
	}
}

func TestProfanityMixedUTF8InlineTelexRegressions(t *testing.T) {
	mustBlock := []string{
		"cưst",
		"băsc kỳ",
		"hiêsp dâm",
		"đoof chó",
		"bê đee",
		"đieesm",
		"đeesch",
		"băsc kyf",
	}
	for _, msg := range mustBlock {
		if !ContainsProfanity(msg) {
			t.Fatalf("expected ContainsProfanity(%q) = true", msg)
		}
	}

	for _, badNick := range []string{"cưst", "băsc kỳ", "bê đee"} {
		if IsSafeNickname(badNick) {
			t.Fatalf("expected IsSafeNickname(%q) = false", badNick)
		}
	}

	mustAllow := []string{
		"bác kỹ tính lắm",
		"miền Bắc rất đẹp",
		"cứu bạn qua đường",
		"đường đi hơi ngoằn ngoèo",
		"trường học rất sáng sủa",
	}
	for _, msg := range mustAllow {
		if ContainsProfanity(msg) {
			t.Fatalf("unexpected ContainsProfanity(%q) = true", msg)
		}
	}
}

func TestDeobfuscationWindowOverflowBypassRegression(t *testing.T) {
	fillerToken := strings.Repeat("ab", 31) + "0"
	overflowPrefix := strings.Join([]string{fillerToken, fillerToken, fillerToken, fillerToken}, " ")
	trailingLeetToken := "z0z0z0z0z0"

	profanityPayload := overflowPrefix + " d3oquantam " + trailingLeetToken
	if !ContainsProfanity(profanityPayload) {
		t.Errorf("expected ContainsProfanity to detect overflow-prefixed obfuscated profanity")
	}
	if IsSafeNickname(profanityPayload) {
		t.Errorf("expected IsSafeNickname to reject overflow-prefixed obfuscated profanity")
	}
}

func TestProfanityUnicodeDashAndHomoglyphRegressions(t *testing.T) {
	mustBlock := []string{
		"l—ồ—n",
		"f—u—c—k",
		"c—ặ—c",
		"đ—ị—t",
		"b—ắ—c k—ỳ",
		"l–ồ–n",
		"l\u2010ồ\u2010n",
		"l\u2212ồ\u2212n",
		"địŧ",
		"vãi lӧn",
		"fʉck",
		"bάc kỳ",
		"dέo hiểu",
		"bέdέ",
		"chέt mẹ",
		"sհit",
		"bїtch",
		"cɑc",
		"địƭ",
		"bёdё",
		"chịcհ",
		"Ꭺsshole",
	}
	for _, msg := range mustBlock {
		if !ContainsProfanity(msg) {
			t.Errorf("expected ContainsProfanity(%q) = true", msg)
		}
	}

	mustAllow := []string{
		"em ổn — cảm ơn bạn",
		"hôm nay — thời tiết đẹp quá",
		"em đi học với cô ấy",
		"tự do ăn cơm tự học khi bị ốm",
		"bạn nữ dễ thương quá",
	}
	for _, msg := range mustAllow {
		if ContainsProfanity(msg) {
			t.Errorf("unexpected ContainsProfanity(%q) = true", msg)
		}
	}
}

func TestProfanityBoundaryAndSplitRegressions(t *testing.T) {
	mustBlock := []string{
		"đồ vô văn hoá",
		"moẹ",
		"chết moẹ",
		"đệt moẹ",
		"con moẹ mày",
		"đù moá",
		"đĩ thoã",
		"bİtch",
		"shİt",
		"b4c kỳy",
		"n4m kỳy",
		"ch0 đẻe",
		"b0p bướmm",
		"ddịt",
		"ddụ",
		"ddéo",
		"d9ịt",
		"dịt9",
		"d9ụ",
		"lòn6",
		"cạc8",
		"cạcw",
		"lòno",
		"lôồồn",
		"căặặc",
		"đưụu",
		"đụưu",
		"l🤡.ồ🤡.n",
		"f(.u.)c(.k)",
		"**đồ b*c kỳ**",
		"**mày s*c vật**",
		"*bạn kh*n nạn*",
		"f * c k !",
		"ba c* ky",
	}
	for _, msg := range mustBlock {
		if !ContainsProfanity(msg) {
			t.Errorf("expected ContainsProfanity(%q) = true", msg)
		}
	}

	mustAllow := []string{
		"c ó 3 que kem",
		"c ó con di hoc",
		"chua nam ky c ó",
		"thoi trung ky c ó",
		"đi ck ?",
		"có ck !",
		"bé dễ !",
		"đi ck *",
		"* đi ck",
		"bé dễ **",
		"*ghi chú* cái lọ*",
		"**đồ** cái lọ*",
		"bạn2 lớp9 cứu từ tựu đoạn9",
	}
	for _, msg := range mustAllow {
		if ContainsProfanity(msg) {
			t.Errorf("unexpected ContainsProfanity(%q) = true", msg)
		}
	}

	if IsSafeNickname("b4c kỳy") || IsSafeNickname("đồ vô văn hoá") || IsSafeNickname("**đồ b*c kỳ**") {
		t.Errorf("expected obfuscated profane nicknames to be rejected")
	}

	ws := acquireWorkspace()
	safePunctViews, _ := tokenizeAndNormalizeIntoWorkspace(ws, "chào bạn! hôm nay bạn khỏe không?", false, false)
	singlePunctViews, _ := tokenizeAndNormalizeIntoWorkspace(ws, "s h i! t", false, false)
	releaseWorkspace(ws)
	if safePunctViews.hasSpacedSymbol {
		t.Errorf("expected hasSpacedSymbol=false for multi-letter words before !/?")
	}
	if !singlePunctViews.hasSpacedSymbol {
		t.Errorf("expected hasSpacedSymbol=true for single-letter word before !")
	}

	if !ContainsFriendMessagesProfanity("ck", []string{"f", "*"}) {
		t.Errorf("expected cross-message symbol run profanity to be detected")
	}
	if !ContainsFriendMessagesProfanity("hoe", []string{"u."}) {
		t.Errorf("expected cross-message punctuated single-char phrase to be detected")
	}
	if !ContainsFriendMessagesProfanity("n", []string{"l.", "ồ"}) {
		t.Errorf("expected cross-message punctuated single-char glued profanity to be detected")
	}
	if !ContainsFriendMessagesProfanity("l", []string{"xạo"}) {
		t.Errorf("expected cross-message short phrase profanity to be detected")
	}
}

func TestProfanityWave2EvasionAndAdversarialScaleRegressions(t *testing.T) {
	mustBlock := []string{
		"loồn",
		"lồon",
		"điịt",
		"địit",
		"cặac",
		"caặc",
		"đụu",
		"cuứt",
		"buồoi",
		"l\u2028ồ\u2028n",
		"f\vu\vc\vk",
		"đ\fị\ft",
		"l⭐ồ⭐n",
		"f★u★c★k",
		"đ◆ị◆t",
		"₫ịt",
		"fⓤcⓚ",
		"cặ¢",
		"l o o f n",
		"d d i t j",
		"c a w c j",
		"b u o o i f",
		"d d e o s",
		"d i 5 t",
		"l o 6 2 n",
		"d 9 i 5 t",
		"sh11t",
		"l00n",
		"c44c",
		"d11t",
		"fuuck",
		"biitch",
		"shiit",
		"*hi du m*",
		"*note bắc k*",
		"*a ăn c**",
		"*a chó d*",
		"*a s*c v*t*",
		"ditjd",
		"ditdj",
		"deosd",
		"deods",
		"dujd",
		"dudj",
		"dixd",
		"lonfo",
		"sh 1 t",
		"ch 1 ch",
		"bu 0 i",
		"l 0n",
		"l0 n",
		"d 1t",
		"d1 t",
		"c 4c",
		"c4 c",
		"dk m",
		"dc m",
		"dk mm",
		"dc mm",
		"lo" + strings.Repeat("\u0302\u0300", 5000) + "n",
		strings.Repeat("a * ", 1000) + "l * n",
	}
	for _, msg := range mustBlock {
		if !ContainsProfanity(msg) {
			t.Errorf("expected ContainsProfanity(%q) = true", msg)
		}
	}

	mustAllow := []string{
		"cứu",
		"lưu",
		"tựu",
		"mưu",
		"a clean sheet of paper",
		"read a book",
		"feel better",
		"cái xoong",
		"*bác kỹ* lắm nhé",
		"*cái lọ* trên bàn",
		"did you see dad",
		"dead wood",
		"good deed",
		"đi 7 giờ",
		"đề 0 điểm",
		"nô 1",
		"dk ma",
		"dc roi",
		"5 dm",
		"1 mm",
		strings.Repeat("a * ", 1000),
	}
	var uniqueSymbols strings.Builder
	for i := 0; i < 300; i++ {
		uniqueSymbols.WriteString("px")
		uniqueSymbols.WriteByte(byte('0' + (i/100)%10))
		uniqueSymbols.WriteByte(byte('0' + (i/10)%10))
		uniqueSymbols.WriteByte(byte('0' + i%10))
		uniqueSymbols.WriteString(" * ")
	}
	mustAllow = append(mustAllow, uniqueSymbols.String())
	for _, msg := range mustAllow {
		if ContainsProfanity(msg) {
			t.Errorf("expected ContainsProfanity(%q) = false", msg)
		}
	}

	crossBlock := []struct {
		recent []string
		curr   string
	}{
		{[]string{"l", "?"}, "n"},
		{[]string{"l*"}, "n"},
		{[]string{"f*"}, "ck"},
		{[]string{"l0"}, "n"},
		{[]string{"d1"}, "t"},
		{[]string{"c4"}, "c"},
		{[]string{"dk"}, "m"},
		{[]string{"dc"}, "m"},
		{[]string{"dk"}, "mm"},
		{[]string{"dc"}, "mm"},
	}
	for _, tc := range crossBlock {
		if !ContainsFriendMessagesProfanity(tc.curr, tc.recent) {
			t.Errorf("expected ContainsFriendMessagesProfanity(%q, %v) = true", tc.curr, tc.recent)
		}
	}

	crossAllow := []struct {
		recent []string
		curr   string
	}{
		{[]string{"đi", "ck"}, "?"},
		{[]string{"đề"}, "0"},
		{[]string{"đi"}, "7"},
		{[]string{"dk"}, "ma"},
		{[]string{"dc"}, "ma"},
	}
	for _, tc := range crossAllow {
		if ContainsFriendMessagesProfanity(tc.curr, tc.recent) {
			t.Errorf("expected ContainsFriendMessagesProfanity(%q, %v) = false", tc.curr, tc.recent)
		}
	}
}
