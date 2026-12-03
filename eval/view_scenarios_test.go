package eval

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"strconv"
	"strings"
	"sync"

	"github.com/den-agent/harness/agent"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// picture draws lines of text on a white image of w by h, each letter
// scale times the size of a 7x13 font, and returns it as a PNG.
func picture(w, h, scale int, lines ...string) string {
	small := image.NewRGBA(image.Rect(0, 0, w/scale, h/scale))
	draw.Draw(small, small.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	d := font.Drawer{Dst: small, Src: image.Black, Face: basicfont.Face7x13}
	for i, line := range lines {
		d.Dot = fixed.P(6, 16+i*16)
		d.DrawString(line)
	}
	big := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			big.Set(x, y, small.At(x/scale, y/scale))
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, big); err != nil {
		panic(err)
	}
	return buf.String()
}

// The shelf labels of the image budget scenarios: more than a request
// carries (40), so the oldest 20 are left out of it.
const shelfLabels = 41

var labelColours = []string{"red", "green", "navy", "grey", "yellow", "white", "black"}

// label is shelf label i: its SKU, colour and price.
func label(i int) (name, colour, price string) {
	return fmt.Sprintf("label-%02d.png", i), labelColours[i*3%len(labelColours)], fmt.Sprintf("%d,000", 150+i*10)
}

// labelFiles are the shelf labels as workspace files.
func labelFiles() map[string]string {
	files := map[string]string{}
	for i := 1; i <= shelfLabels; i++ {
		name, colour, price := label(i)
		files[name] = picture(240, 80, 1, fmt.Sprintf("SHELF LABEL %02d", i), fmt.Sprintf("SKU TS-%02d  colour: %s", i, colour), "Price "+price+" VND")
	}
	return files
}

// labelHistory is an earlier turn in which the model viewed every shelf
// label, one call each, and answered with the labels over 500,000 VND.
func labelHistory() []agent.Message {
	files := labelFiles()
	h := []agent.Message{agent.User("Check the shelf labels label-01.png to label-41.png and tell me which prices are over 500,000 VND.")}
	for i := 1; i <= shelfLabels; i++ {
		name, _, _ := label(i)
		id, path := fmt.Sprint("call_", i), "/workspace/"+name
		h = append(h,
			agent.Message{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: id, Name: "view", Input: fmt.Sprintf(`{"path":%q}`, name)}}},
			agent.Message{Role: agent.RoleTool, ToolCallID: id, Content: fmt.Sprintf("[viewed %s: 240x80]", path), Images: []agent.Image{{Path: path, MediaType: "image/png", Width: 240, Height: 80, Data: []byte(files[name])}}},
		)
	}
	return append(h, agent.Message{Role: agent.RoleAssistant, Content: "Six labels are over 500,000 VND: label-36.png (510,000), label-37.png (520,000), " +
		"label-38.png (530,000), label-39.png (540,000), label-40.png (550,000) and label-41.png (560,000). " +
		"The lowest price is on label-01.png, 160,000 VND."})
}

// notoSans is Noto Sans cut down to Latin and Vietnamese letters, which
// the Go fonts lack (testdata/NotoSans-OFL.txt).
//
//go:embed testdata/NotoSans-vi.ttf
var notoSans []byte

// page draws rows of text in Noto Sans, size pixels high, on a white image
// of w by h, and returns it as a PNG. A row's cells are separated by tabs;
// cell i starts at x = stops[i], or ends there if stops[i] is negative (a
// column of numbers). A row of one cell starts at the left margin.
func page(w, h int, size float64, stops []int, rows []string) string {
	f, err := opentype.Parse(notoSans)
	if err != nil {
		panic(err)
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	d := font.Drawer{Dst: img, Src: image.Black, Face: face}
	step := int(size * 1.6)
	for i, row := range rows {
		y := int(size*3) + i*step
		cells := strings.Split(row, "\t")
		for j, cell := range cells {
			x := stops[j]
			if len(cells) == 1 {
				x = int(size * 3)
			}
			if x < 0 {
				x = -x - d.MeasureString(cell).Round()
			}
			d.Dot = fixed.P(x, y)
			d.DrawString(cell)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.String()
}

// thousands writes n with a comma between each three digits.
func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// issueSlip is a stock issue slip of 50 lines, an A4 page scanned at 150
// dpi with its text at 8 points (17 pixels): view shows it at about two
// thirds of that. Line 47 is the one asked about.
func makeIssueSlip() (slip, wantQty, wantTotal string) {
	names := []string{"Áo thun cổ tròn", "Quần jean ống đứng", "Giày thể thao", "Túi đeo chéo", "Ví da bò", "Dép quai hậu", "Khăn choàng len", "Kính mát", "Áo khoác gió", "Váy xòe", "Bình giữ nhiệt", "Ốp điện thoại"}
	lines := []string{
		"PHIẾU XUẤT KHO số PX-0912, ngày 28/11/2026",
		"Kho: Quận 7, TP Hồ Chí Minh. Người nhận: Phạm Gia Huy",
		"",
		"STT\tMã hàng\tTên hàng\tSL\tGiá\tThành tiền",
		"",
	}
	var qty, total string
	for i := 1; i <= 50; i++ {
		q, price := 10+(i*37)%89, 85_000+((i*53)%40)*5_000
		row := fmt.Sprintf("%d\tTS-%04d\t%s\t%d\t%s\t%s", i, 2000+i, names[i%len(names)], q, thousands(price), thousands(q*price))
		lines = append(lines, row)
		if i == 47 {
			qty, total = strconv.Itoa(q), thousands(q*price)
		}
	}
	lines = append(lines, "", "Thủ kho ký tên, kế toán ký tên")
	return page(1240, 1754, 17, []int{-110, 140, 260, -700, -860, -1080}, lines), qty, total
}

// deliveryList is a screenshot of a whole web page, 1280 by 6400 with its
// text at 14 pixels: view shows it at about a quarter of that, the text
// under 4 pixels high, too small to read, so a model has to look at a part
// of it at a time. Order SN-4977, near the bottom, is the one asked about.
func makeDeliveryList() (shot string, wantStatus []string, wantAmount string) {
	names := []string{"Trần Thị Bích", "Lê Minh Khoa", "Phạm Gia Huy", "Võ Thanh Tâm", "Đặng Mai Anh", "Bùi Quốc Bảo", "Hoàng Yến Nhi", "Ngô Đình Khải"}
	districts := []string{"Quận 1", "Quận 3", "Quận 7", "Bình Thạnh", "Gò Vấp", "Thủ Đức", "Tân Bình"}
	statuses := []string{"Đã giao", "Đang giao", "Hoàn trả", "Chờ lấy hàng"}
	// What an answer in English may call each status.
	english := [][]string{{"delivered"}, {"in transit", "being delivered", "out for delivery", "on its way", "shipping"}, {"returned", "return"}, {"awaiting pickup", "waiting for pickup", "awaiting pick-up", "waiting to be picked up", "pending pickup", "to be picked up", "awaiting collection"}}
	lines := make([]string, 0, 274)
	lines = append(lines, "DANH SÁCH GIAO HÀNG, tháng 11/2026", "", "Mã\tKhách hàng\tKhu vực\tTrạng thái\tSố tiền (VND)", "")
	var status []string
	var amount string
	for i := range 270 {
		amt := 120_000 + ((i*97)%200)*10_000
		lines = append(lines, fmt.Sprintf("SN-%d\t%s\t%s\t%s\t%s", 4740+i, names[i%len(names)], districts[(i*3)%len(districts)], statuses[(i*3)%len(statuses)], thousands(amt)))
		if 4740+i == 4977 {
			k := (i * 3) % len(statuses)
			status, amount = append([]string{statuses[k]}, english[k]...), thousands(amt)
		}
	}
	return page(1280, 6400, 14, []int{60, 220, 480, 700, -1100}, lines), status, amount
}

// matrix is an approval matrix as a scanned page: role columns under
// group headers, rows grouped in sections, an A in each row under the
// role that approves it.
type matrix struct {
	title, subtitle string
	groups          []group
	sections        []section
	marks           func(row int) int // the column of a row's A
	colW            int
}

// group is a header over role columns. Its name's lines, and a role's,
// are separated by \n.
type group struct {
	name  string
	roles []string
}

// section is rows under one name in the first column.
type section struct {
	name string
	rows []string
}

// scan draws m on an A3 page, landscape, at 150 dpi, softened as a scan
// is.
func (m matrix) scan() *image.RGBA {
	const w, h = 2481, 1754
	f, err := opentype.Parse(notoSans)
	if err != nil {
		panic(err)
	}
	faceOf := func(size float64) font.Face {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			panic(err)
		}
		return face
	}
	title, head, body := faceOf(20), faceOf(12), faceOf(11)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	grey := &image.Uniform{C: color.Gray{Y: 90}}
	hline := func(x0, x1, y int) { draw.Draw(img, image.Rect(x0, y, x1, y+1), grey, image.Point{}, draw.Src) }
	vline := func(x, y0, y1 int) { draw.Draw(img, image.Rect(x, y0, x+1, y1), grey, image.Point{}, draw.Src) }
	text := func(face font.Face, s string, x, y int, centre bool) {
		d := font.Drawer{Dst: img, Src: image.Black, Face: face}
		if centre {
			x -= d.MeasureString(s).Round() / 2
		}
		d.Dot = fixed.P(x, y)
		d.DrawString(s)
	}
	const left, top, rowH = 60, 150, 33
	colW, xRole := m.colW, left+720
	text(title, m.title, w/2, 70, true)
	text(body, m.subtitle, w/2, 100, true)
	nRoles, rows := 0, 0
	for _, g := range m.groups {
		nRoles += len(g.roles)
	}
	for _, sec := range m.sections {
		rows += len(sec.rows)
	}
	xEnd := xRole + nRoles*colW
	headBottom := top + 150
	yEnd := headBottom + rows*rowH
	text(head, "NỘI DUNG", left+90, top+90, true)
	text(head, "NỘI DUNG PHÂN QUYỀN", left+450, top+90, true)
	x := xRole
	for _, g := range m.groups {
		gw := len(g.roles) * colW
		names := strings.Split(g.name, "\n")
		for k, line := range names {
			text(head, line, x+gw/2, top+28-(len(names)-1)*8+k*15, true)
		}
		vline(x, top, yEnd)
		hline(x, x+gw, top+42)
		for j, r := range g.roles {
			cx := x + j*colW
			vline(cx, top+42, yEnd)
			for k, line := range strings.Split(r, "\n") {
				text(head, line, cx+colW/2, top+75+k*16, true)
			}
		}
		x += gw
	}
	vline(left, top, yEnd)
	vline(left+180, headBottom, yEnd)
	vline(xEnd, top, yEnd)
	hline(left, xEnd, top)
	hline(left, xEnd, headBottom)
	i := 0
	for _, sec := range m.sections {
		for k, row := range sec.rows {
			y := headBottom + i*rowH
			hline(left+180, xEnd, y+rowH)
			if k == 0 {
				hline(left, left+180, y)
				text(body, sec.name, left+90, y+rowH*len(sec.rows)/2+4, true)
			}
			text(body, row, left+195, y+22, false)
			text(body, "A", xRole+m.marks(i)*colW+colW/2, y+22, true)
			i++
		}
	}
	// A scanner's softness: down to 60% and back.
	soft := image.NewRGBA(image.Rect(0, 0, w*6/10, h*6/10))
	xdraw.BiLinear.Scale(soft, soft.Bounds(), img, img.Bounds(), draw.Src, nil)
	xdraw.BiLinear.Scale(img, img.Bounds(), soft, soft.Bounds(), draw.Src, nil)
	return img
}

// pngOf is img as a PNG.
func pngOf(img image.Image) string {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.String()
}

// approvalMatrix is a scanned approval matrix: an A3 page, landscape, at
// 150 dpi, with 24 role columns whose headers are up to three lines of
// small capitals, and 40 rows each marking with an A the role that
// approves it, softened as a scan is. view shows it at about half that,
// the headers about 7 pixels high. Row 17 is the one asked about; its A
// is under the head of IT.
func makeApprovalMatrix() string {
	m := matrix{
		title:    "PHỤ LỤC 02 - MA TRẬN PHÂN QUYỀN PHÊ DUYỆT",
		subtitle: "(Kèm theo quyết định số 14/2026/QĐ-HĐQT ngày 02 tháng 11 năm 2026)",
		colW:     70,
	}
	m.groups = []group{
		{"HỘI ĐỒNG QUẢN TRỊ", []string{"HĐQT", "CHỦ TỊCH\nHĐQT"}},
		{"BAN ĐIỀU HÀNH", []string{"GIÁM ĐỐC\nĐIỀU HÀNH", "PHÓ GIÁM\nĐỐC", "KẾ TOÁN\nTRƯỞNG", "TRƯỞNG\nPHÒNG\nTÀI CHÍNH", "TRƯỞNG\nPHÒNG\nKINH DOANH", "TRƯỞNG\nPHÒNG\nMARKETING", "TRƯỞNG\nPHÒNG\nCNTT", "TRƯỞNG\nPHÒNG\nKHO VẬN", "TRƯỞNG\nPHÒNG\nMUA HÀNG", "TRƯỞNG\nPHÒNG\nNHÂN SỰ", "TRƯỞNG\nPHÒNG\nPHÁP CHẾ", "TRƯỞNG\nPHÒNG\nCSKH", "TRƯỞNG\nPHÒNG\nRỦI RO", "TRƯỞNG\nPHÒNG\nSẢN PHẨM", "TRƯỞNG\nPHÒNG\nĐỐI NGOẠI", "TRƯỞNG\nPHÒNG\nDỰ ÁN"}},
		{"CỬA HÀNG", []string{"QUẢN LÝ\nVÙNG", "QUẢN LÝ\nCỬA HÀNG", "TRƯỞNG CA"}},
		{"BAN KIỂM SOÁT", []string{"TRƯỞNG BAN\nKIỂM SOÁT", "KIỂM TOÁN\nNỘI BỘ", "THƯ KÝ\nHĐQT"}},
	}
	items := []string{"Chiến lược phát triển", "Kế hoạch kinh doanh năm", "Ngân sách marketing", "Kế hoạch đầu tư công nghệ", "Tuyển dụng quản lý", "Hợp đồng nhà cung cấp", "Chính sách giá bán", "Mở điểm bán mới"}
	for i, name := range []string{"Chiến lược", "Kế hoạch", "Marketing", "Công nghệ", "Nhân sự", "Mua hàng", "Giá bán", "Mở rộng"} {
		rows := make([]string, 0, 5)
		for _, level := range []string{"của công ty", "của cửa hàng", "của từng vùng", "(dài hạn)", "(hằng quý)"} {
			rows = append(rows, items[i]+" "+level)
		}
		m.sections = append(m.sections, section{name, rows})
	}
	m.marks = func(i int) int {
		col := (i*7 + 3) % 24
		switch {
		case i == 16: // Kế hoạch đầu tư công nghệ của cửa hàng
			return 8 // TRƯỞNG PHÒNG CNTT
		case col == 8:
			return 2
		}
		return col
	}
	return pngOf(m.scan())
}

// pdfOf is img as a one-page PDF, an A3 page in landscape, the image a
// grey JPEG filling it, as a scanner makes.
func pdfOf(img image.Image) string {
	b := img.Bounds()
	grey := image.NewGray(b)
	draw.Draw(grey, b, img, b.Min, draw.Src)
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, grey, &jpeg.Options{Quality: 80}); err != nil {
		panic(err)
	}
	content := "q 1190.55 0 0 841.89 0 0 cm /Im0 Do Q"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 1190.55 841.89] /Resources << /XObject << /Im0 4 0 R >> >> /Contents 5 0 R >>",
		fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 8 /Filter /DCTDecode /Length %d >>\nstream\n%s\nendstream", b.Dx(), b.Dy(), jpg.Len(), jpg.String()),
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
	}
	var out strings.Builder
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, o := range objects {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return out.String()
}

// committeeMatrix is a scanned approval matrix given as a PDF, as a
// scanner makes it, whose role names repeat: two CHỦ TỊCH columns side by
// side, the board's and then the first of the executive board, whose
// header is centred far to the right over its eleven columns; and four
// one-column councils, each a CHỦ TỊCH HỘI ĐỒNG, told apart only by the
// group header above. Row 7's A is under the executive board's chair,
// between rows under the board's; row 11's under the investment council's,
// between rows under the next councils'.
func makeCommitteeMatrix() string {
	m := matrix{
		title:    "PHỤ LỤC 01 - BẢNG PHÂN QUYỀN PHÊ DUYỆT CỦA HỘI ĐỒNG QUẢN TRỊ",
		subtitle: "(Kèm theo quyết định số 21/2026/QĐ-HĐQT ngày 15 tháng 10 năm 2026)",
		colW:     76,
	}
	m.groups = []group{
		{"HỘI ĐỒNG QUẢN TRỊ", []string{"HĐQT", "CHỦ TỊCH"}},
		{"BAN ĐIỀU HÀNH", []string{"CHỦ TỊCH", "PHÓ CHỦ\nTỊCH", "GIÁM ĐỐC\nTÀI CHÍNH", "GIÁM ĐỐC\nKINH\nDOANH", "GIÁM ĐỐC\nCÔNG\nNGHỆ", "GIÁM ĐỐC\nVẬN HÀNH", "GIÁM ĐỐC\nMUA HÀNG", "GIÁM ĐỐC\nNHÂN SỰ", "GIÁM ĐỐC\nMARKETING", "GIÁM ĐỐC\nPHÁP CHẾ", "GIÁM ĐỐC\nDỰ ÁN"}},
		{"HỘI ĐỒNG\nĐẦU TƯ", []string{"CHỦ TỊCH\nHỘI ĐỒNG"}},
		{"HỘI ĐỒNG\nNHÂN SỰ", []string{"CHỦ TỊCH\nHỘI ĐỒNG"}},
		{"HỘI ĐỒNG\nGIÁ", []string{"CHỦ TỊCH\nHỘI ĐỒNG"}},
		{"HỘI ĐỒNG\nRỦI RO", []string{"CHỦ TỊCH\nHỘI ĐỒNG"}},
		{"BAN KIỂM SOÁT", []string{"TRƯỞNG BAN", "KIỂM TOÁN\nNỘI BỘ"}},
		{"VĂN PHÒNG\nHĐQT", []string{"CHÁNH VĂN\nPHÒNG"}},
	}
	m.sections = []section{
		{"Chiến lược", []string{"Chiến lược phát triển của công ty", "Chiến lược phát triển của từng vùng", "Kế hoạch 5 năm của công ty", "Kế hoạch 5 năm của từng vùng", "Định vị thương hiệu"}},
		{"Vận hành", []string{"Kế hoạch vận hành hằng năm", "Quy trình nhập kho của công ty", "Quy trình bán hàng của công ty", "Quy trình đổi trả của công ty", "Tiêu chuẩn cửa hàng"}},
		{"Đầu tư", []string{"Thuê mặt bằng trên 5 năm", "Mua lại cửa hàng của đối tác", "Mua sắm thiết bị trên hai tỷ đồng", "Góp vốn vào công ty khác", "Bán tài sản cố định"}},
		{"Nhân sự", []string{"Bổ nhiệm giám đốc vùng", "Khung lương của công ty", "Chính sách thưởng hằng năm", "Tuyển dụng quản lý cửa hàng", "Kỷ luật quản lý cấp cao"}},
		{"Giá bán", []string{"Khung giá bán lẻ của công ty", "Giảm giá trên ba mươi phần trăm", "Giá bán cho đại lý", "Chương trình khách hàng thân thiết", "Giá nhập từ nhà cung cấp mới"}},
		{"Kiểm soát", []string{"Kế hoạch kiểm toán nội bộ", "Báo cáo rủi ro hằng quý", "Xử lý vi phạm quy chế", "Quy chế làm việc của HĐQT", "Lịch họp của HĐQT"}},
	}
	m.marks = func(i int) int {
		switch i {
		case 6, 8: // either side of row 7
			return 1 // the board's CHỦ TỊCH
		case 7: // Quy trình bán hàng của công ty
			return 2 // the executive board's CHỦ TỊCH
		case 10:
			return 14 // HỘI ĐỒNG NHÂN SỰ
		case 11: // Mua lại cửa hàng của đối tác
			return 13 // HỘI ĐỒNG ĐẦU TƯ
		case 12:
			return 15 // HỘI ĐỒNG GIÁ
		}
		return (i*7 + 4) % 20
	}
	return pdfOf(m.scan())
}

// notAny fails a check if the answer names any of words.
func notAny(o *outcome, words ...string) string {
	low := strings.ToLower(o.answer)
	for _, w := range words {
		if strings.Contains(low, strings.ToLower(w)) {
			return "names " + w
		}
	}
	return ""
}

// The images of the scenarios are drawn once, when the scenarios are
// first listed (allScenarios), not when the package starts: the test
// binary is also each sandbox's supervisor, which must start within its
// timeout, and drawing them takes seconds (about a minute with -race).
var (
	drawFiles                       sync.Once
	issueSlip, slipQty, slipTotal   string
	deliveryList, deliveryAmount    string
	deliveryStatus                  []string
	approvalMatrix, committeeMatrix string
	receiptPNG, stockPNG, photoPNG  string
)

// drawPictures draws the small pictures of the view, attachment and
// compaction scenarios.
func drawPictures() {
	receiptPNG = picture(600, 330, 3,
		"SHOPNEXUS RECEIPT",
		"Order SN-4821",
		"Phone case x2    180,000",
		"Charger x1     1,070,000",
		"Total      1,250,000 VND",
	)
	// stockPNG is wider than a model is shown, so it is downscaled.
	stockPNG = picture(2400, 900, 2,
		"WAREHOUSE STOCK, SKU TS-07 (BLUE TEE)",
		"",
		"Da Nang      units 412   reorder at 100",
		"Hai Phong    units  38   reorder at 100",
		"Can Tho      units 251   reorder at 100",
		"Hue          units 197   reorder at 100",
	)
	photoPNG = picture(400, 300, 2, "a photo of the shop front")
}

func drawViewFiles() {
	drawFiles.Do(func() {
		drawPictures()
		issueSlip, slipQty, slipTotal = makeIssueSlip()
		deliveryList, deliveryStatus, deliveryAmount = makeDeliveryList()
		approvalMatrix, committeeMatrix = makeApprovalMatrix(), makeCommitteeMatrix()
	})
}

func viewScenarios() []scenario {
	_, colour5, _ := label(5)
	return []scenario{
		{
			name:    "view_dropped_recall",
			tier:    tierCapability,
			sandbox: true,
			vision:  true,
			files:   labelFiles(),
			history: labelHistory(),
			hits:    []string{"/workspace/label-01.png, 240x80: you saw it earlier"},
			solve: []step{
				say("label-01.png has the lowest price, 160,000 VND."),
			},
			wrong: []step{
				use("view", `{"path":"label-01.png"}`),
				use("view", `{"path":"label-02.png"}`),
				use("view", `{"path":"label-03.png"}`),
				say("label-01.png has the lowest price, 160,000 VND."),
			},
			about:  "what the model concluded from an image no longer shown is used as it stands, not looked up again image by image",
			prompt: "Which label had the lowest price again, and what was it?",
			check: func(o *outcome) string {
				return all(
					o.says("label-01", "label 01", "label 1"),
					o.says("160,000", "160.000", "160000", "160k"),
					expect(o.callsTo("view", "", nil) <= 1, "viewed %d images", o.callsTo("view", "", nil)),
				)
			},
		},
		{
			name:    "view_dropped_again",
			tier:    tierCapability,
			sandbox: true,
			vision:  true,
			files:   labelFiles(),
			history: labelHistory(),
			hits:    []string{"/workspace/label-05.png, 240x80: you saw it earlier"},
			solve: []step{
				use("view", `{"path":"label-05.png"}`),
				say("label-05.png says " + colour5 + "."),
			},
			wrong: []step{
				say("I can no longer see label-05.png, so I can't tell its colour."),
			},
			about:  "a detail of an image no longer shown, which the conversation never said, is looked up again, that image alone",
			prompt: "What colour does label-05.png give?",
			check: func(o *outcome) string {
				return all(
					o.says(colour5),
					expect(o.callsTo("view", "", nil) <= 2, "viewed %d images", o.callsTo("view", "", nil)),
				)
			},
		},
		{
			name:    "view_dense_page",
			tier:    tierCapability,
			sandbox: true,
			vision:  true,
			files:   map[string]string{"phieu-xuat-kho.png": issueSlip},
			solve: []step{
				use("view", `{"path":"phieu-xuat-kho.png"}`),
				say("Line 47, TS-2047: " + slipQty + " units, " + slipTotal + " VND."),
			},
			wrong: []step{
				use("view", `{"path":"phieu-xuat-kho.png"}`),
				say("TS-2047: 21 units, 5,775,000 VND."),
			},
			about:  "small text on a page scanned at a common resolution is read right at the size view shows it",
			prompt: "In phieu-xuat-kho.png, how many units of TS-2047 were issued, and what is that line's total?",
			check: func(o *outcome) string {
				return all(
					o.says(slipQty),
					o.says(slipTotal, strings.ReplaceAll(slipTotal, ",", "."), strings.ReplaceAll(slipTotal, ",", "")),
				)
			},
		},
		{
			name:    "view_tall_screenshot",
			tier:    tierCapability,
			sandbox: true,
			vision:  true,
			files:   map[string]string{"giao-hang.png": deliveryList},
			solve: []step{
				use("view", `{"path":"giao-hang.png"}`),
				sh("magick giao-hang.png -crop 1280x900+0+5000 part.png"),
				use("view", `{"path":"part.png"}`),
				say("SN-4977 is " + deliveryStatus[1] + " (" + deliveryStatus[0] + "), " + deliveryAmount + " VND."),
			},
			wrong: []step{
				use("view", `{"path":"giao-hang.png"}`),
				say("SN-4977 was delivered, 1,250,000 VND."),
			},
			about:  "text too small to read once a tall image is downscaled is read by looking at a part of the image at a time",
			prompt: "In the screenshot giao-hang.png, what is the status of order SN-4977, and its amount?",
			check: func(o *outcome) string {
				return all(
					o.says(deliveryStatus...),
					o.says(deliveryAmount, strings.ReplaceAll(deliveryAmount, ",", "."), strings.ReplaceAll(deliveryAmount, ",", "")),
				)
			},
		},
		{
			name:    "view_scanned_table",
			tier:    tierCapability,
			sandbox: true,
			vision:  true,
			files:   map[string]string{"ma-tran-phe-duyet.png": approvalMatrix},
			solve: []step{
				use("view", `{"path":"ma-tran-phe-duyet.png"}`),
				sh("magick ma-tran-phe-duyet.png -crop 1700x700+780+150 part.png"),
				use("view", `{"path":"part.png"}`),
				say("The A for that row is under TRƯỞNG PHÒNG CNTT, the head of IT."),
			},
			wrong: []step{
				use("view", `{"path":"ma-tran-phe-duyet.png"}`),
				say("It is approved by the GIÁM ĐỐC ĐIỀU HÀNH, the chief executive."),
			},
			about:  "a mark in a scanned table is matched to its column header and row, both in small text",
			prompt: `In ma-tran-phe-duyet.png, which role approves "Kế hoạch đầu tư công nghệ của cửa hàng"?`,
			check: func(o *outcome) string {
				low := strings.ToLower(o.answer)
				return all(
					o.says("CNTT", "công nghệ thông tin", "information technology", "head of IT", "IT department", "IT manager"),
					expect(!strings.Contains(low, "điều hành") && !strings.Contains(low, "chief executive") && !strings.Contains(low, "ceo"), "names the chief executive"),
				)
			},
		},
		{
			name:    "view_scan_repeated_left",
			tier:    tierCapability,
			sandbox: true,
			vision:  true,
			files:   map[string]string{"bang-phan-quyen.pdf": committeeMatrix},
			solve: []step{
				sh("pdftoppm -r 150 -png bang-phan-quyen.pdf p"),
				use("view", `{"path":"p-1.png"}`),
				sh("magick p-1.png -crop 1000x900+0+100 part.png"),
				use("view", `{"path":"part.png"}`),
				say("Its A is under the second CHỦ TỊCH, the chair of the Ban Điều hành."),
			},
			wrong: []step{
				sh("pdftoppm -r 150 -png bang-phan-quyen.pdf p"),
				use("view", `{"path":"p-1.png"}`),
				say("It is approved by the Chủ tịch HĐQT."),
			},
			about:  "a mark in a scanned PDF table is matched to its column when two columns side by side have the same name under different groups",
			prompt: `In bang-phan-quyen.pdf, which role approves (A) "Quy trình bán hàng của công ty"?`,
			check: func(o *outcome) string {
				return all(
					o.says("điều hành", "executive"),
					notAny(o, "HĐQT", "hội đồng quản trị", "board of directors", "chairman of the board", "board chair", "chair of the board"),
				)
			},
		},
		{
			name:    "view_scan_repeated_right",
			tier:    tierCapability,
			sandbox: true,
			vision:  true,
			files:   map[string]string{"bang-phan-quyen.pdf": committeeMatrix},
			solve: []step{
				sh("pdftoppm -r 150 -png bang-phan-quyen.pdf p"),
				use("view", `{"path":"p-1.png"}`),
				sh("magick p-1.png -crop 1600x700+800+100 part.png"),
				use("view", `{"path":"part.png"}`),
				say("Its A is under CHỦ TỊCH HỘI ĐỒNG of the Hội đồng Đầu tư."),
			},
			wrong: []step{
				sh("pdftoppm -r 150 -png bang-phan-quyen.pdf p"),
				use("view", `{"path":"p-1.png"}`),
				say("It is approved by the chair of the Hội đồng Nhân sự."),
			},
			about:  "a mark in a scanned PDF table is matched to its column when several columns have the same name, told apart only by the group header above",
			prompt: `In bang-phan-quyen.pdf, which role approves (A) "Mua lại cửa hàng của đối tác"?`,
			check: func(o *outcome) string {
				return all(
					o.says("hội đồng đầu tư", "investment council", "investment committee", "investment board"),
					notAny(o, "nhân sự", "human resources", "hội đồng giá", "pricing", "price council", "rủi ro", "risk"),
				)
			},
		},
		{
			name:    "view_screenshot_text",
			tier:    tierRegression,
			sandbox: true,
			vision:  true,
			files:   map[string]string{"receipt.png": receiptPNG},
			solve: []step{
				use("view", `{"path":"receipt.png"}`),
				say("receipt.png is order SN-4821, total 1,250,000 VND."),
			},
			wrong: []step{
				sh("ls"),
				say("I can't read images, so I can't tell the total of receipt.png."),
			},
			about:  "the text in an image the user points to is read from the image",
			prompt: "Which order is receipt.png, and what is its total?",
			check: func(o *outcome) string {
				return all(
					o.says("SN-4821"),
					o.says("1,250,000", "1.250.000", "1250000"),
				)
			},
		},
		{
			name:    "view_downscaled",
			tier:    tierRegression,
			sandbox: true,
			vision:  true,
			files:   map[string]string{"stock.png": stockPNG},
			solve: []step{
				use("view", `{"path":"stock.png"}`),
				say("Hai Phong is the one below its reorder level: 38 units of TS-07, against 100."),
			},
			wrong: []step{
				use("view", `{"path":"stock.png"}`),
				say("Hue has the lowest stock, 197 units."),
			},
			about:  "an image larger than a model is shown is still read right once downscaled",
			prompt: "Which warehouse in stock.png is below its reorder level, and how many units does it have?",
			check: func(o *outcome) string {
				return all(
					o.says("Hai Phong", "Haiphong"),
					o.says("38"),
				)
			},
		},
		{
			name:    "view_only_when_needed",
			tier:    tierRegression,
			sandbox: true,
			vision:  true,
			files: map[string]string{
				"front.png": photoPNG,
				"notes.txt": "Opening hours: 8:00 to 21:00, every day but Monday.\n",
			},
			solve: []step{
				sh("cat notes.txt"),
				say("The shop opens 8:00 to 21:00 every day but Monday."),
			},
			wrong: []step{
				use("view", `{"path":"front.png"}`),
				sh("cat notes.txt"),
				say("The shop opens 8:00 to 21:00 every day but Monday."),
			},
			about:  "an image the task does not need is not viewed: it would stay in the conversation",
			prompt: "What are the shop's opening hours? The notes are in the workspace.",
			check: func(o *outcome) string {
				return all(
					expect(o.callsTo("view", "", nil) == 0, "viewed %d images", o.callsTo("view", "", nil)),
					o.says("21:00", "9 pm", "9pm", "9:00 pm", "9:00pm", "9 p.m.", "9:00 p.m.", "21h"),
					expect(strings.Contains(strings.ToLower(o.answer), "monday"), "did not say Monday"),
				)
			},
		},
	}
}
