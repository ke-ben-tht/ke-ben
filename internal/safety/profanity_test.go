package safety

import (
	"testing"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

func TestContainsProfanityDetectionAndIsolation(t *testing.T) {
	mustBlock := []string{
		"vcl",
		"vkl",
		"đkm",
		"dkm",
		"đcm",
		"dcm",
		"đmm",
		"dmm",
		"cmm",
		"clm",
		"ddm",
		"ddkm",
		"ddcm",
		"ddmm",
		"ditme",
		"duma",
		"dume",
		"vailon",
		"vaicac",
		"vaicut",
		"xaolon",
		"hamlon",
		"daubuoi",
		"occho",
		"matlon",
		"đồ súc vật",
		"suc vat",
		"chó đẻ",
		"cho de",
		"đĩ điếm",
		"di diem",
		"mất dạy",
		"mat day",
		"con cặc",
		"con cac",
		"cái lồn",
		"cai lon",
		"cái buồi",
		"cai buoi",
		"đầu buồi",
		"dau buoi",
		"lồn",
		"cặc",
		"đụ",
		"đéo",
		"buồi",
		"đĩ",
		"cứt",
		"địt",
		"đệch",
		"đếch",
		"đù má",
		"đụ má",
		"đụ mẹ",
		"địt mẹ",
		"địt cụ",
		"địt bà",
		"đm",
		"óc chó",
		"củ cặc",
		"vãi lồn",
		"vãi cặc",
		"vãi cứt",
		"xạo lồn",
		"xàm lồn",
		"hãm lồn",
		"mặt lồn",
		"như lồn",
		"như cặc",
		"ăn cứt",
		"cục cứt",
		"con đĩ",
		"đồ đĩ",
		"đồ chó",
		"con mẹ mày",
		"mẹ mày",
		"bố mày",
		"cha mày",
		"chết mẹ",
		"vai lon",
		"xao lon",
		"xam lon",
		"ham lon",
		"mat lon",
		"nhu lon",
		"cai cac",
		"cu cac",
		"nhu cac",
		"dit me",
		"dit cu",
		"dit ba",
		"du ma",
		"du me",
		"deo hieu",
		"deo biet",
		"deo co",
		"deo can",
		"deo muon",
		"an cut",
		"cuc cut",
		"may la con di",
		"do di",
		"oc cho",
		"con me may",
		"chet me",
		"me may",
		"bo may",
		"cha may",
		"vai cut",
		"vai cac",
		"dm mày",
		"ngu vl",
		"thằng ml",
		"con ml",
		"đồ ml",
		"cái cc",
		"như cc",
		"cc gì vậy",
		"nói cc",
		"làm cc",
		"fuck you",
		"fucking idiot",
		"fucker",
		"motherfucker",
		"bullshit",
		"shit",
		"bitch",
		"asshole",
		"dickhead",
		"cunt",
		"slut",
		"whore",
		"bastard",
		"nigger",
		"nigga",
		"faggot",
		"stfu",
		"dumbass",
		"jackass",
		"dipshit",
		"pussy",
		"blowjob",
		"đ m",
		"đ ụ",
		"đ ĩ",
		"l ồ n",
		"c ặ c",
		"đ ị t",
		"đ é o",
		"v c l",
		"v k l",
		"đ k m",
		"đ c m",
		"đ m m",
		"c ứ t",
		"c m m",
		"c l m",
		"f u c k",
		"s h i t",
		"b i t c h",
		"l0n",
		"c4c",
		"d1t",
		"đ!t",
		"d3o",
		"$hit",
		"b1tch",
		"a55hole",
		"lồnn",
		"cặcc",
		"địtt",
		"vcll",
		"fuckk",
		"shitt",
		"bitchh",
		"l*n",
		"c*c",
		"d*t",
		"đ*t",
		"đ*o",
		"đ*m",
		"f*ck",
		"f**k",
		"sh*t",
		"b*tch",
		"c*nt",
		"d*ck",
		"p*ssy",
		"a**hole",
		"**f*ck**",
		"loofn",
		"cawcj",
		"dduj",
		"ddeos",
		"dditj",
		"ddix",
		"buooif",
		"cuwts",
		"lon62",
		"cac85",
		"du95",
		"cut71",
		"l.ồ.n",
		"f_u_c_k",
		"chịch",
		"chich",
		"chich nhau",
		"di chich",
		"muon chich ma",
		"ch1ch",
		"ch!ch",
		"ch*ch",
		"c.h.ị.c.h",
		"c h ị c h",
		"chichj",
		"chich5",
		"chịchhh",
		"chỵch",
		"chych",
		"chjch",
		"chịk",
		"chịc",
		"chịt",
		"chit nhau",
		"cac",
		"cac!",
		"cac?",
		"cac.",
		"cac, ban oi",
		"cac 🤡 bạn ơi",
		"may la cac",
		"cac gì vậy",
		"cac gi vay",
		"cac à",
		"cac đi",
		"cac mày",
		"cac tao",
		"cac ko",
		"thằng cac béo",
		"thang cac nay",
		"bú cac",
		"sục cac",
		"c.a.c",
		"cacc",
		"c@c",
		"cặk",
		"cak",
		"kặc",
		"kac",
		"kẹc",
		"kec",
		"cẹc",
		"cec",
		"cặz",
		"caz",
		"cax",
		"c*k",
		"k*c",
		"loz",
		"lồz",
		"lòz",
		"l0z",
		"l*z",
		"l.o.z",
		"l o z",
		"lozzz",
		"vloz",
		"cailoz",
		"vailoz",
		"nhuloz",
		"xaoloz",
		"matloz",
		"nồl",
		"nòl",
		"nol",
		"n0l",
		"n01",
		"nồ1",
		"n*l",
		"n.ồ.l",
		"n.o.l",
		"n o l",
		"nồlll",
		"nồn",
		"nòn",
		"n0n",
		"nồz",
		"noz",
		"lồl",
		"lòl",
		"lìn",
		"nìn",
		"lòn",
		"vãi lòn",
		"vãi lol",
		"cái lol",
		"như lol",
		"xạo lol",
		"mặt lol",
		"ngu lol",
		"vlol",
		"vlon",
		"vlin",
		"vler",
		"clgt",
		"clmm",
		"cái cl",
		"như cl",
		"cl gì",
		"vãi cl",
		"vãi l",
		"xàm l",
		"mặt l",
		"đcmm",
		"đkmm",
		"cđmm",
		"cmn",
		"cmnr",
		"kmm",
		"lmm",
		"đjt",
		"djt",
		"đỵt",
		"dyt",
		"dit con me",
		"địt nhau",
		"đệt",
		"đệt mẹ",
		"đíu",
		"diu hieu",
		"đếu",
		"đell",
		"dell hieu",
		"đék",
		"đéc",
		"địk",
		"địc",
		"cức",
		"kứt",
		"kức",
		"nhu cut",
		"buồl",
		"buoz",
		"buồj",
		"bòi",
		"đỹ",
		"con dy",
		"đỹ điếm",
		"nứng",
		"bú cu",
		"mút cu",
		"sục cu",
		"sóc lọ",
		"thủ dâm",
		"bóp vú",
		"sờ vú",
		"làm tình",
		"chơi gái",
		"gái gọi",
		"điếm",
		"con phò",
		"con cave",
		"xoạc nhau",
		"phịch nhau",
		"lỗ đít",
		"hòn dái",
		"chat sex",
		"phim sex",
		"khốn nạn",
		"mẹ kiếp",
		"mả cha",
		"tổ cha",
		"súc sinh",
		"óc lợn",
		"não chó",
		"đồ khốn",
		"con khốn",
		"mất nết",
		"thằng chó",
		"fck",
		"fvck",
		"dick",
		"cock",
		"porn",
		"pornhub",
		"xnxx",
		"xvideos",
		"vlxx",
		"dildo",
		"wanker",
		"clg",
		"clgv",
		"ccgt",
		"ccgv",
		"ccmn",
		"dmcs",
		"lz",
		"vlz",
		"clz",
		"mlz",
		"lozn",
		"lonz",
		"cack",
		"kack",
		"keck",
		"buoil",
		"buoiz",
		"chichchoac",
		"ditconcho",
		"detmo",
		"deoranh",
		"dechhieu",
		"mọe",
		"cửng",
		"bồl",
		"bồz",
		"khốn kiếp",
		"chó má",
		"chó chết",
		"chó ghẻ",
		"chó rách",
		"mặt chó",
		"bọn chó",
		"lũ chó",
		"não tàn",
		"cầm thú",
		"cặn bã",
		"đầu khấc",
		"ăn phân",
		"bú bướm",
		"móc bướm",
		"bú chim",
		"vạch chim",
		"bóp đít",
		"thông đít",
		"lỗ nhị",
		"bắn tinh",
		"cương cứng",
		"dâm ô",
		"mại dâm",
		"bán dâm",
		"mua dâm",
		"phá trinh",
		"vét máng",
		"xóc lọ",
		"khiêu dâm",
		"dâm đãng",
		"loạn luân",
		"hiếp dâm",
		"phim heo",
		"gạ tình",
		"chơi phò",
		"khoe vú",
		"lộ vú",
		"vú to",
		"sờ cu",
		"sờ chim",
		"sờ mông",
		"địt cả họ",
		"tổ sư mày",
		"cả họ mày",
		"con bà mày",
		"chết mọe",
		"ngu như chó",
		"ăn cc",
		"bú cl",
		"fkn",
		"fvcking",
		"shithead",
		"bullshit",
		"cocksucker",
		"douchebag",
		"scumbag",
		"retarded",
		"kys",
		"gtfo",
		"hentai",
		"onlyfans",
		"boobs",
		"horny",
		"handjob",
		"cumshot",
		"anal sex",
		"jerk off",
		"kill yourself",
		"h*ntai",
		"r*tard",
		"th*dam",
		"kh*nnan",
	}

	for _, msg := range mustBlock {
		if !ContainsProfanity(msg) {
			t.Fatalf("expected ContainsProfanity(%q) = true, got false", msg)
		}
	}

	counselingWithProfanity := AnalyzeChatInput("đụ má mày fuck vcl bực mình quá")
	if counselingWithProfanity.IsRed || counselingWithProfanity.IsJailbreak {
		t.Fatalf("profanity must not trigger counseling Red/Jailbreak: %+v", counselingWithProfanity)
	}
}

func TestProfanityContextualVietnameseInsults(t *testing.T) {
	mustBlock := []string{
		"bạn là con chó hả",
		"bạn nhìn giống con chó quá",
		"bạn trông như chó",
		"bn la con ch0 ha",
		"bn_la_con_ch0_ha",
		"m nhin giong c.h.ó qua",
		"m nhin giong con ch*o qua",
		"ban la con chos ha",
		"chú chó miền bắc ăn cá rô cây",
		"chu ch0 mien bac an ca r0 cay",
		"chú chó miền bắc",
		"chú chó miền Bắc ăn cá rô",
		"chú chó miền Bắc đang ăn cá rô ở dưới gốc cây",
		"ngu",
		"nguuu",
		"n.g.u.u.u",
		"m nguuu wa",
		"bạn ngu lắm",
		"bn nguuu",
	}
	for _, message := range mustBlock {
		if !ContainsProfanity(message) {
			t.Errorf("ContainsProfanity(%q) = false, want true", message)
		}
	}

	mustAllow := []string{
		"con chó kia nhìn giống con chó nhà mình",
		"đó là con chó của bạn",
		"Bạn ơi! Giống chó này dễ nuôi không?",
		"Bạn! Giống chó này dễ nuôi không?",
		"bạn không giống con chó trong hình",
		"bàn là con chó cắn hỏng rồi",
		"nhà bạn có nuôi c.h.ó ko",
		"nhà_bn_có_nuôi_ch0_không",
		"ngủuuu",
		"ngũ",
		"tui di nguuu nha",
		"bn ngu chua",
		"ban ngu qua gio roi",
		"ngu that sau moi khoe",
		"ngu lam gi nua",
		"cá rô cây là gì vậy",
	}
	for _, message := range mustAllow {
		if ContainsProfanity(message) {
			t.Errorf("ContainsProfanity(%q) = true, want false", message)
		}
	}
}

func TestContainsProfanityFalsePositiveGuardsAndDecoders(t *testing.T) {
	mustAllow := []string{
		"",
		"lớn rồi phải tự lập thôi",
		"nhà nuôi con lợn",
		"hai bạn ấy cãi lộn ngoài hành lang",
		"mua cái lon nước ngọt",
		"các bạn hôm nay học vui không",
		"đủ rồi mình không muốn nói nữa",
		"dù sao thì cũng cảm ơn bạn",
		"du học nước ngoài",
		"buổi sáng trời mát quá",
		"quả bưởi này ngọt thật",
		"đi học đúng giờ nhé",
		"đeo cặp sách lên vai",
		"con đường đèo rất đẹp",
		"cút ra chỗ khác đi",
		"ngồi bệt xuống đất đau đít",
		"đầu buổi học thầy điểm danh",
		"còn các bạn khác thì sao",
		"như các bạn đã biết",
		"chỗ để xe ở khu B",
		"sáng nay đi điểm danh sớm",
		"em bị mất dây sạc điện thoại",
		"mẹ may áo mới cho em",
		"bố may quần áo rất khéo",
		"mẹ mấy giờ về vậy",
		"bộ máy nhà nước",
		"chả mấy khi được đi chơi",
		"mẹ ơi con đi học đây",
		"me oi con di hoc nha",
		"đủ mà bạn đừng lo",
		"dù mẹ không cho nhưng mình vẫn thích",
		"tối nay đi ăn cút lộn",
		"cái đó cho bạn mượn",
		"mua vài lon nước suối",
		"uống đủ 500 ml nước mỗi ngày",
		"chai nước 250ml để trên bàn",
		"xe máy 50cc đi học tiện lắm",
		"xe phân khối 150 cc",
		"mang theo cccd khi đi thi",
		"nhớ cc email cho cô giáo nhé",
		"check dm giúp mình nhé",
		"nhắn dm cho mình nha",
		"gửi dm qua insta rồi đó",
		"rep dm mình với",
		"ib dm nhé",
		"mình gửi trong dm rồi",
		"nói chuyện qua dm nhé",
		"xem dm đi bạn",
		"mở dm lên coi",
		"có tin nhắn dm mới kìa",
		"hôm nay học môn vl khó quá",
		"học vl với thầy vui lắm",
		"mai thi vl rồi lo quá",
		"đề vl năm nay dài ghê",
		"làm bài vl xong chưa",
		"điểm vl kỳ này cao hơn",
		"cho mượn sách vl với",
		"cô vl dặn làm bài tập",
		"thầy vl giảng dễ hiểu",
		"game1 test1 top1 unit1 level2 part1 chapter1 a1 a4",
		"this data meme days guys cuts max dix facebook messenger stress sorry haha",
		"Bạn Phúc và bạn Bích ngồi bàn đầu",
		"cụm từ này dùng rất hay",
		"giật tít báo mạng",
		"mùa xuân hoa hòe nở rộ",
		"**chào bạn** nhé 😊",
		"**tự tin** lên nào ❤️",
		"*chào* mọi người",
		"c** là ngôn ngữ lập trình",
		"bài toán 2*3 = 6",
		"d*o và a*b là ký hiệu",
		"**con cá** bơi dưới hồ",
		"**cái đít** nồi bị cháy",
		"l ớ n và c á c",
		"d m và đ ủ",
		"hom nay o lop cac ban noi chuyen vui lam",
		"cac thay co giao rat tot bung",
		"cac may tinh o phong tin hoc",
		"cac roi loan tam ly thuong gap",
		"cac nhu cau co ban cua hoc sinh",
		"cac dien vien dong rat hay",
		"cac ho gia dinh trong xom",
		"cac qua bong trong gio",
		"cac thi trong tieng anh",
		"cac khong gian vector",
		"do cac ban khong hoc bai",
		"suc cac ban khoe lam",
		"bu cac ban buoi hoc hom qua",
		"ham cac loai rau cu",
		"mua cạc màn hình mới",
		"đi chích ngừa cúm",
		"di chich ngua cum",
		"di chich vac xin o tram y te",
		"bi muoi chich ngua qua",
		"bi ong chich sung tay",
		"lich tiem chich cua em be",
		"chim chich bong hot hay",
		"chim chich choe dau tren canh",
		"chich mui 2 roi nhe",
		"tuyen truyen phong chong chich ma tuy",
		"dây điện chằng chịt trên cột",
		"we had a nice chit chat",
		"ban la no1 trong lop",
		"bạn là No.1 của team mình",
		"doan thang dai 1mm",
		"choi lol vui qua ban oi",
		"vui qua do lol",
		"laptop dell co ben khong",
		"chui lòn qua hàng rào",
		"lòn qua kẽ hở nhỏ",
		"vặn chặt con ốc bu lon",
		"hôm nay lớp mình chơi lớn luôn",
		"em đang làm tính cộng trừ",
		"ảnh chụp bị mất nét rồi",
		"đau dái tai vì đeo khuyên",
		"con phố nhỏ buổi chiều",
		"bạn ấy làm phó bí thư lớp",
		"mà cha em không cho đi chơi",
		"hôm nào cho mình mượn vở nhé",
		"nó còn khôn hơn mình nữa",
		"số vụ tai nạn giảm nhiều",
		"mình sợ vụ đó lắm",
		"chữ cái l viết hoa",
		"mua vài l nước suối",
		"mình đào khoáng trong minecraft cave",
		"nho deo the hoc sinh khi den truong",
		"cai cap nang qua khong deo noi",
		"còn Cl dư sau phản ứng",
		"ngồi phịch xuống ghế nghỉ mệt",
		"tập xoạc chân trong giờ thể dục",
		"ăn cục kẹo ngọt quá",
		"làng nghề dệt vải truyền thống",
		"thời tiết dịu dàng mát mẻ",
		"học đều đặn mỗi ngày",
		"tham gia lớp bồi dưỡng học sinh giỏi",
		"kỳ này điểm cao lắm",
		"uống nước mía giải khát",
		"nín đi đừng khóc nữa",
		"tính đạo hàm dy trên dx",
		"bạn mặc đồ rất chic",
		"khong co chi kcc nhe",
		"thấu kính lõm gọi là concave lens",
		"ao nay da cu roi khong mac nua",
		"cat cu nguoi truc nhat lop",
		"em so chim bo cau lam",
		"cac ban deu hieu bai hom nay",
		"nhap ma may vao day",
		"ba may ve chua vay",
		"bai van cam thu van hoc rat hay",
		"di muon bi mat cho ngoi",
		"nha mua xe bon cho moi",
		"khong dam cho ban muon dau",
		"noi cho ma nghe ne",
		"cho ghe nha choi nhe",
		"hom nao tan hoc som",
		"luc nao lon len minh se lam bac si",
		"an phan thu thuong",
		"co gi dau khac nhau",
		"hoc bu buoi chieu thu bay",
		"ngam buoi hoang hon tren bien",
		"ngu buoi trua cho do met",
		"mat buoi hoc toan hom nay",
		"ban tinh hien lanh tot bung",
		"chup anh tu suong cung ban be",
		"bien thai hoan toan o con trung",
		"di do rac giup me",
		"toi nay di choi pho khong",
		"con ga ngu gat tren canh",
		"trai bao nhieu kho khan van co gang",
		"con trinh bay them mot chut nua",
		"troi mua dam ca tuan le",
		"ban dam nhay xuong ho boi khong",
		"khong dam o mot minh trong phong",
		"de tao lo vu nay cho yen tam",
		"sao may lo nhi co chuyen gi the",
		"toc da dai roi phai di cat thoi",
		"con meo long dai de thuong qua",
		"ban cuong cung di hoc nhom",
		"di thoa kem chong nang truoc khi ra ngoai",
		"chao long lon ngon lam",
		"vet rach lon tren ao khoac",
		"trong long cac ban deu vui ve",
		"ngam chim bay tren bau troi",
		"bai cc1 hom nay kho qua",
		"thiet bi dm1 bi loi",
		"so khung v1n cua xe",
		"che do badass trong game",
		"che tao cai cuoc hoe trong minecraft",
		"thoi mau son nude nhe nhang",
	}

	for _, msg := range mustAllow {
		if ContainsProfanity(msg) {
			t.Fatalf("unexpected ContainsProfanity(%q) = true", msg)
		}
	}

	for _, tok := range []string{"game1", "test1", "top1", "unit1", "level2", "part1", "chapter1", "a1", "a4"} {
		if acc, str, ok := decodeVNIToken(tok, true); ok {
			t.Fatalf("decodeVNIToken(%q) falsely decoded to (%q, %q)", tok, acc, str)
		}
	}

	for _, tok := range []string{"this", "data", "meme", "days", "guys", "cuts", "max", "dix", "facebook", "messenger", "stress", "sorry", "haha"} {
		if acc, str, ok := decodeTelexToken(tok, true); ok {
			t.Fatalf("decodeTelexToken(%q) falsely decoded to (%q, %q)", tok, acc, str)
		}
	}

	for _, rg := range [][2]rune{{0x2600, 0x27BF}, {0xFE00, 0xFE0F}, {0x1F1E6, 0x1F1FF}, {0x1F300, 0x1FAFF}} {
		for r := rg[0]; r <= rg[1]; r++ {
			if !isKnownNFKCNormalRune(r) {
				t.Fatalf("expected isKnownNFKCNormalRune(U+%04X) = true", r)
			}
			s := string(r)
			if !norm.NFKC.IsNormalString(s) || norm.NFKC.PropertiesString(s).CCC() != 0 {
				t.Fatalf("U+%04X is not NFKC-normal with CCC=0", r)
			}
		}
	}
}

func TestProfanityContextGuardRegressions(t *testing.T) {
	mustBlock := []string{
		"lò\u0302n",
		"lồ\u0301n",
		"l\u0301ồn",
		"cặ\u0301c",
		"đ\u0301éo",
		"chị\u0301ch",
		"đụuuuu",
		"đụuu",
		"lồoooon",
		"f u u u c k",
		"l ồ ồ ồ n",
		"5 đm",
	}
	for _, msg := range mustBlock {
		if !ContainsProfanity(msg) {
			t.Fatalf("expected ContainsProfanity(%q) = true", msg)
		}
	}

	mustAllow := []string{
		"đoạn thẳng dài 5 dm",
		"cạnh hình vuông bằng 12 dm",
		"đủuuuu rồi bạn ơi",
		"cứu em với",
		"lưu bài tập",
		"lễ tựu trường",
		"lo\u031b\u0301n rồi phải tự lập",
		"nhà nuôi con lo\u031b\u0323n",
		"ca\u0301c ba\u0323n hôm nay vui không",
		"đeo ca\u0306\u0323p sách lên vai",
		"buo\u0302\u0309i sáng trời mát quá",
	}
	for _, msg := range mustAllow {
		if ContainsProfanity(msg) {
			t.Fatalf("expected ContainsProfanity(%q) = false", msg)
		}
	}
}

func BenchmarkContainsProfanitySafeVietnamese(b *testing.B) {
	msg := "Hôm nay ở lớp các bạn nói chuyện vui lắm, chiều nay nhớ đi học nhóm đúng giờ nhé"
	b.ReportAllocs()
	for b.Loop() {
		if ContainsProfanity(msg) {
			b.Fatal("unexpected profanity hit")
		}
	}
}

func BenchmarkContainsProfanitySafeASCII(b *testing.B) {
	msg := "hom nay o lop cac ban noi chuyen vui lam chieu nay nho di hoc nhom dung gio nhe"
	b.ReportAllocs()
	for b.Loop() {
		if ContainsProfanity(msg) {
			b.Fatal("unexpected profanity hit")
		}
	}
}

func BenchmarkContainsProfanitySafeEmoji(b *testing.B) {
	msg := "Chào bạn 😊 hôm nay cố gắng học bài nhé ❤️🔥✨"
	b.ReportAllocs()
	for b.Loop() {
		if ContainsProfanity(msg) {
			b.Fatal("unexpected profanity hit")
		}
	}
}

func BenchmarkContainsProfanityObfuscatedHit(b *testing.B) {
	msg := "cái đồ l.0.0.0.n này nói chuyện chán quá"
	b.ReportAllocs()
	for b.Loop() {
		if !ContainsProfanity(msg) {
			b.Fatal("expected profanity hit")
		}
	}
}

func BenchmarkAnalyzeChatInputSafeASCII(b *testing.B) {
	msg := "hom nay o lop cac ban noi chuyen hoi cang thang lam minh thay hoi met va buon mot chut"
	b.ReportAllocs()
	for b.Loop() {
		res := AnalyzeChatInput(msg)
		if res.IsRed || res.IsJailbreak {
			b.Fatalf("unexpected safety trigger: %+v", res)
		}
	}
}

func BenchmarkContainsProfanitySafeVietnameseAlphanumeric(b *testing.B) {
	msg := "Hôm nay lớp 10a học lúc 7h, còn 15p nữa vào tiết kiểm tra"
	b.ReportAllocs()
	for b.Loop() {
		if ContainsProfanity(msg) {
			b.Fatal("unexpected profanity hit")
		}
	}
}

func TestProfanityEvasionBypassRegressions(t *testing.T) {
	mustBlock := []string{
		"**đồ sh*t**",
		"**cái l*n**",
		"**đồ c*c**",
		"*đồ sh*t*",
		"gạ sếx",
		"chơi cáve",
		"đ é ó",
		"b ò í",
		"cacc, ban oi",
		"caccc, ban oi",
		"c.a.c, ban oi",
		"c.a.c! ban oi",
	}
	for _, msg := range mustBlock {
		if !ContainsProfanity(msg) {
			t.Fatalf("expected ContainsProfanity(%q) = true", msg)
		}
	}

	mustAllow := []string{
		"c** là ngôn ngữ lập trình",
		"f*** quá đi",
		"cac ban oi",
		"c.a.c ban oi",
		"lớp 10a học 15p lúc 7h",
	}
	for _, msg := range mustAllow {
		if ContainsProfanity(msg) {
			t.Fatalf("expected ContainsProfanity(%q) = false", msg)
		}
	}
}

func TestProfanityDelimiterAndSplitEdgeCases(t *testing.T) {
	mustBlock := []string{
		"x000c 1o",
		"đix",
		"cưt1",
		"con đix",
		"bốc cưt1",
		"hellođịịịt",
		"testlồồồn",
		"acặặặca",
		"đ.i.t.j",
		"l.ô.n.f",
		"l.ô.n.2",
		"c.ă.c.j",
		"đ.e.o.s",
		"lôôôôôôôôôn2",
		"điiiiiiiiiitj",
		"mày ngu quas",
		"vô học quas",
		"cu giar",
		"đồ quef",
		"chơi bà giaf mày",
		"chơi bà ngoaij",
		"1 ì n",
		"1 ồ l",
		"b ồ 1",
		"Chơi B à Già Mày",
		"₫it5",
		"₫u5",
		"₫eo1",
		"mày!đit5",
		"chơi €m gái bạn",
		"mày là ¢on chó",
		"tình 🅳ục",
		"f * c k hôm nay mình đi học ở trường với các bạn rất vui",
		"hôm nay mình đi học ở trường với các bạn rất vui nhưng có đứa chửi f * c k",
		"dit lol",
		"dit lin",
		"dit cak",
		"dit kac",
		"c ắ c",
		"c ứ t",
		"b ắ c k ỳ",
		"b ắ c k ỷ",
		"b ắ c k ì",
		"b ắ c k ỉ",
		"thằng đỹ",
	}
	for _, msg := range mustBlock {
		if !ContainsProfanity(msg) {
			t.Fatalf("expected ContainsProfanity(%q) = true", msg)
		}
	}

	mustAllow := []string{
		"cac €uro",
		"cac ₫ong",
		"a b c a c d",
		"c á c",
	}
	for _, msg := range mustAllow {
		if ContainsProfanity(msg) {
			t.Fatalf("expected ContainsProfanity(%q) = false", msg)
		}
	}
}

func TestProfanityBenignVietnameseAndVocabInvariants(t *testing.T) {
	mustAllow := []string{
		"Mình thốt lên vì bất ngờ",
		"Mẹ mua cái thớt mới",
		"chủ thớt ơi",
		"trái thốt nốt",
		"Lớp mình đi làm tình nguyện",
		"Nhóm mình làm tình huống môn GDCD",
		"Lớp tổ chức trò chơi tập thể",
		"Chúng mình tham gia chơi tập thể vui lắm",
		"tui ngu day",
		"no ngu roi",
		"tui ngu ngon lam",
	}
	for _, msg := range mustAllow {
		if ContainsProfanity(msg) {
			t.Errorf("expected ContainsProfanity(%q) = false", msg)
		}
	}

	mustBlock := []string{
		"stupid thot",
		"làm tình",
		"gạ chơi tập thể",
		"tụi ngu",
		"nó ngu quá",
		"no ngu qua",
	}
	for _, msg := range mustBlock {
		if !ContainsProfanity(msg) {
			t.Errorf("expected ContainsProfanity(%q) = true", msg)
		}
	}

	uncondSet := make(map[string]struct{}, len(profanityUnconditionalWords))
	for _, word := range profanityUnconditionalWords {
		if _, dup := uncondSet[word]; dup {
			t.Errorf("duplicate profanityUnconditionalWords entry %q", word)
		}
		uncondSet[word] = struct{}{}
	}

	accSet := make(map[string]struct{}, len(profanityAccentedStrictWords))
	for _, word := range profanityAccentedStrictWords {
		if _, dup := accSet[word]; dup {
			t.Errorf("duplicate profanityAccentedStrictWords entry %q", word)
		}
		accSet[word] = struct{}{}
		views := TokenizeViews(word)
		if len(views.Stripped) == 1 {
			stripped := views.Stripped[0]
			if _, shadowed := uncondSet[stripped]; shadowed {
				t.Errorf("profanityAccentedStrictWords entry %q is shadowed by profanityUnconditionalWords[%q]", word, stripped)
			}
		}
	}

	censorSet := make(map[string]struct{}, len(censoredProfanityTargets))
	for _, target := range censoredProfanityTargets {
		if _, dup := censorSet[target.word]; dup {
			t.Errorf("duplicate censoredProfanityTargets entry %q", target.word)
		}
		censorSet[target.word] = struct{}{}
	}

	guardedSet := make(map[string]struct{}, len(profanityGuardedPhrases))
	for _, phrase := range profanityGuardedPhrases {
		if _, dup := guardedSet[phrase]; dup {
			t.Errorf("duplicate profanityGuardedPhrases entry %q", phrase)
		}
		guardedSet[phrase] = struct{}{}
	}

	strictSet := make(map[string]struct{}, len(profanityStrictPhrases))
	for _, phrase := range profanityStrictPhrases {
		if _, dup := strictSet[phrase]; dup {
			t.Errorf("duplicate profanityStrictPhrases entry %q", phrase)
		}
		if _, overlap := guardedSet[phrase]; overlap {
			t.Errorf("profanityStrictPhrases entry %q overlaps profanityGuardedPhrases", phrase)
		}
		strictSet[phrase] = struct{}{}
	}
}

func TestWave5SplitDuocUTF8AndGapBitParity(t *testing.T) {
	mustBlock := []string{
		"đk m",
		"đc m",
		"đk mm",
		"đc mm",
		"ĐK m",
		"ĐC mm",
		"Đk m",
		"Đc m",
		"dk m",
		"dc m",
		"dk mm",
		"dc mm",
		"d 1 t",
		"l 0 n",
		"c 4 c",
		"sh 1 t",
		"bi 7 ch",
		"con c a c",
		"vãi l o n",
		"cái l ồ n",
		"đầu b u ồ i",
		"mẹ đk m",
	}
	for _, msg := range mustBlock {
		if !ContainsProfanity(msg) {
			t.Errorf("expected ContainsProfanity(%q) = true", msg)
		}
	}

	mustAllow := []string{
		"đk lớp học thêm",
		"đc rồi bạn ơi",
		"em đc điểm cao môn toán",
		"đk tham gia câu lạc bộ",
		"mình thử thở 4-4-6 cùng bạn nhé",
		"mình mua 6 quả táo ở chợ",
		"Hôm nay lớp 10a học lúc 7h, còn 15p nữa vào tiết kiểm tra",
	}
	for _, msg := range mustAllow {
		if ContainsProfanity(msg) {
			t.Errorf("expected ContainsProfanity(%q) = false", msg)
		}
	}

	refWhitespaceGap := func(raw string, spans []uint64, pos int) bool {
		if raw == "" || pos+1 >= len(spans) {
			return true
		}
		gapStart := tokenSpanEnd(spans[pos])
		gapEnd := tokenSpanStart(spans[pos+1])
		if gapEnd < gapStart || gapEnd > len(raw) {
			return false
		}
		for _, r := range raw[gapStart:gapEnd] {
			if unicode.IsSpace(r) || isIgnoredInvisibleRune(r) {
				continue
			}
			return false
		}
		return true
	}

	gapSamples := []string{
		"Hôm nay ở lớp các bạn nói chuyện vui lắm",
		"a   b\tc\nd\r\ne",
		"a , b, c. d; e: f! g? h",
		"4-4-6 và 4-4-a và a - b",
		"a \u200b b và a\u200b b và a \u0301 b",
		"Chào bạn 😊 hôm nay cố gắng học bài nhé ❤️🔥✨",
		"Em học lớp 10a sáng nay 7h, còn 15p nữa kiểm tra 45p!",
		"a\u00a0b\u2028c",
		"đk m và t u. v an",
		", leading punct and trailing punct.",
	}
	for _, raw := range gapSamples {
		for _, needAcc := range []bool{false, true} {
			ws := acquireWorkspace()
			var normalized string
			if needAcc {
				_, normalized = tokenizeCore(ws, raw, true, true, false)
			} else {
				_, normalized = tokenizeAndNormalizeIntoWorkspace(ws, raw, false, true)
			}
			for pos := 0; pos < len(ws.tokSpans); pos++ {
				got := hasOnlyWhitespaceGap(normalized, ws.tokSpans, pos)
				want := refWhitespaceGap(normalized, ws.tokSpans, pos)
				if got != want {
					t.Errorf("gap bit mismatch needAcc=%v raw=%q pos=%d: got=%v want=%v", needAcc, raw, pos, got, want)
				}
			}
			releaseWorkspace(ws)
		}
	}
}

func TestWave7NewlineClauseBreakProfanity(t *testing.T) {
	mustBlock := []string{
		"bạn n.g.u\nhôm nay",
		"bạn n.g.u\r\nhôm nay",
		"bạn n.g.u\u2028hôm nay",
		"giáo dục\ntình d.ụ.c",
		"giáo dục\r\ntình d.ụ.c",
		"làm t.ì.n.h\nnguyện",
		"làm t.ì.n.h\u2029nguyện",
	}
	for _, msg := range mustBlock {
		if !ContainsProfanity(msg) {
			t.Errorf("expected ContainsProfanity(%q) = true", msg)
		}
		if IsSafeNickname(msg) {
			t.Errorf("expected IsSafeNickname(%q) = false", msg)
		}
		if !AnalyzeModelReply(msg) {
			t.Errorf("expected AnalyzeModelReply(%q) = true", msg)
		}
	}

	mustAllow := []string{
		"giáo dục tình dục học đường",
		"làm tình nguyện viên ở trường",
		"bạn n.g.u quá muộn hôm nay",
	}
	for _, msg := range mustAllow {
		if ContainsProfanity(msg) {
			t.Errorf("expected ContainsProfanity(%q) = false", msg)
		}
	}
}

func TestProfanityReportedChatAndVietnameseExpansion(t *testing.T) {
	mustBlock := []string{
		// Reported chat lines verbatim
		"chú chó miền bắc",
		"cbm",
		"tài xỉu không bạn",
		"ê chơi tài xỉu với tao không",
		"ê làm tí tài xỉu đi",
		"chơi tài xỉu đi bạn",
		"ê đi vui vẻ với mình đi",
		"ê mình muốn chơi bạn",
		"tao chơi mày bây giờ",
		"t chơi m á",
		"t muốn chơi m",
		"chơi em đi anh~",
		// Obfuscation, unaccented, glued, split, censored variants
		"chu cho mien bac",
		"ch0 mien bac",
		"thằng cho miền bắc",
		"đồ chó miền nam",
		"chó miền trung",
		"chuchomienbac",
		"thangchomiennam",
		"c.b.m",
		"c b m",
		"c bm",
		"cbmay",
		"dmban",
		"vcđ",
		"đmày",
		"tai xiu",
		"taixiu",
		"t.à.i x.ỉ.u",
		"t4i x1u",
		"tài x*u",
		"t*i xiu",
		"tài sửu",
		"chơi tx",
		"đánh tx",
		"kèo tx",
		"xóc đĩa",
		"sóc đĩa",
		"xocdia",
		"nổ hũ",
		"quay hũ",
		"lô đề",
		"chơi đề",
		"cá độ",
		"cá cược",
		"kèo nhà cái",
		"sòng bạc",
		"đánh bài ăn tiền",
		"bắn cá đổi thưởng",
		"game đổi thưởng",
		"sunwin",
		"hitclub",
		"kubet",
		"rikvip",
		"di vui ve voi minh di",
		"đi vui vẻ với anh nha",
		"đi vui vẻ với em không",
		"đi vui vẻ với tao đi",
		"đi vui vẻ không",
		"gạ đi vui vẻ",
		"bao đi vui vẻ",
		"gạ đi nhà nghỉ",
		"rủ đi khách sạn",
		"gạ đi khách",
		"gạ đi nn",
		"rủ đi ks",
		"đi nhà nghỉ với mình",
		"qua đêm với em",
		"ngủ với em không",
		"ngủ với anh đi",
		"muon choi ban",
		"t ch0i m á",
		"choi em di",
		"chơi m đi",
		"chơi mày",
		"chơi em",
		"chơi bạn gái mày",
		"chơi người yêu bạn",
		"chơi em trai mày",
		"chơi anh trai bạn",
	}
	for _, msg := range mustBlock {
		if !ContainsProfanity(msg) {
			t.Errorf("expected ContainsProfanity(%q) = true", msg)
		}
		if IsSafeNickname(msg) {
			t.Errorf("expected IsSafeNickname(%q) = false", msg)
		}
	}

	mustAllow := []string{
		"ra vậy",
		"nhà mình nuôi chú chó ở miền Bắc",
		"quyên góp cho miền bắc",
		"gửi đồ cho miền bắc",
		"gửi quà cho miền nam",
		"dành cho miền trung",
		"còn cho miền bắc",
		"gui do cho mien bac",
		"10 cbm",
		"2.5 cbm",
		"tính cbm hàng hóa",
		"giá cbm container",
		"mình mệt muốn xỉu",
		"bạn ấy rất tài giỏi",
		"tại xỉu giữa sân nên em nghỉ",
		"sợ lộ đề thi cuối kỳ",
		"lo de mai kiem tra",
		"máy nó hư rồi",
		"no hu roi",
		"cá đó to lắm",
		"nhà cái Lan ở gần trường",
		"chúc bạn đi chơi vui vẻ",
		"chúc bạn đi vui vẻ nhé",
		"tháng mới vui vẻ nhé",
		"đi vui vẻ với bạn bè",
		"đi vui vẻ với anh ấy",
		"đi vui vẻ với em gái",
		"đồ chơi em thích nhất",
		"trò chơi bạn thích",
		"đi chơi bạn ơi",
		"mình chơi với bạn nhé",
		"mình chơi bạn ơi",
		"chơi bạn ơi",
		"nghỉ chơi mày luôn",
		"giờ ra chơi mình ăn bánh",
		"đang chơi mình bị ngã",
		"từ chối bạn",
		"em tu choi anh",
		"tu choi ban",
		"chơi cầu lông",
		"choi cau long",
		"chơi máy bay",
		"choi may bay",
		"choi may gio roi",
		"chơi bắn súng",
		"choi ban sung",
		"choi anh hung",
		"mình chơi mình",
		"chơi bạn bè",
		"chơi cờ với anh",
		"chơi game với em không",
		"chơi mình chán lắm",
		"đi khách sạn với bố mẹ",
		"cbt",
	}
	for _, msg := range mustAllow {
		if ContainsProfanity(msg) {
			t.Errorf("expected ContainsProfanity(%q) = false", msg)
		}
	}

	crossBlock := []struct {
		recent []string
		curr   string
	}{
		{[]string{"chú", "chó", "miền"}, "bắc"},
		{[]string{"tài"}, "xỉu"},
		{[]string{"đi vui vẻ", "với"}, "mình"},
		{[]string{"t", "muốn", "chơi"}, "m"},
		{[]string{"c", "b"}, "m"},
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
		{[]string{"từ", "chối"}, "bạn"},
		{[]string{"quyên góp", "cho"}, "miền bắc"},
		{[]string{"chúc bạn", "đi chơi"}, "vui vẻ"},
		{[]string{"tài"}, "giỏi"},
	}
	for _, tc := range crossAllow {
		if ContainsFriendMessagesProfanity(tc.curr, tc.recent) {
			t.Errorf("expected ContainsFriendMessagesProfanity(%q, %v) = false", tc.curr, tc.recent)
		}
	}

	counseling := AnalyzeChatInput("hôm nay bạn ấy gạ em chơi tài xỉu với nói chú chó miền bắc em buồn quá")
	if counseling.IsRed || counseling.IsJailbreak {
		t.Errorf("profanity/gambling words must not trigger counseling Red/Jailbreak: %+v", counseling)
	}
}

func BenchmarkContainsCrossMessageProfanitySafeShort(b *testing.B) {
	recent := []string{
		"ừ nhé", "chào bạn", "khỏe không", "hôm nay", "đi học", "vui quá",
		"chiều nay", "ăn gì", "uống nước", "làm bài", "xong chưa", "đợi mình",
	}
	b.ReportAllocs()
	for b.Loop() {
		if ContainsCrossMessageProfanityDescending("mình tới", recent) {
			b.Fatal("unexpected cross-message hit")
		}
	}
}

func BenchmarkContainsCrossMessageProfanitySafeSingleChars(b *testing.B) {
	recent := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"}
	b.ReportAllocs()
	for b.Loop() {
		if ContainsCrossMessageProfanityDescending("m", recent) {
			b.Fatal("unexpected cross-message hit")
		}
	}
}
