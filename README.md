# RhythmBeat: Mechanical Rhythm Arena

## Cách chơi / How to play
**VI:** Bấm đúp `index.html`, chọn bài và độ khó, nhấn **Chơi**. Gõ `D F J K` hoặc chạm vào làn, giữ phím với nốt dài, `Esc` để tạm dừng.

**EN:** Double-click `index.html`, pick a track and difficulty, press **Chơi** (Play). Hit `D F J K` or tap a lane, hold for long notes, `Esc` pauses.

Điểm / Score: PERFECT ±50 ms (+300), GREAT ±100 ms (+150), GOOD ±150 ms (+50), MISS (reset combo).
Hạng / Rank: S+ ≥98%, S ≥95%, A ≥90%, B ≥80%, C.

## Đồng bộ thời gian / Timing sync
**VI:** Ba bài có sẵn được render trước bằng `OfflineAudioContext`. Vị trí nốt luôn tính từ `AudioContext.currentTime - t0` (trừ `outputLatency` nếu trình duyệt hỗ trợ), nên tụt FPS chỉ làm hình kém mượt chứ không làm lệch nhịp.

**EN:** The built-in tracks are pre-rendered with `OfflineAudioContext`. Note positions are derived from `AudioContext.currentTime - t0` (minus `outputLatency` where available), so frame drops never cause drift.

## FFT Beat Detection
**VI:** Với nhạc tải lên, `AnalyserNode` nghe tín hiệu gốc, còn loa phát qua `DelayNode` trễ 2 giây. Mỗi khung hình, game tính spectral flux (tổng phần năng lượng tăng giữa hai phổ), so với trung bình gần đây; vượt ngưỡng thì sinh nốt. Âm trầm vào làn D/F, âm cao vào J/K. Đây là phương pháp heuristic nên nhịp không chính xác bằng bản nốt soạn tay, và phụ thuộc tốc độ khung hình.

**EN:** For uploaded files, the `AnalyserNode` hears the source while the speakers get it through a 2 s `DelayNode`. Each frame computes spectral flux and compares it with the recent average; a peak spawns a note (bass to D/F, treble to J/K). This is a heuristic, so it is less precise than a hand-made chart and depends on frame rate.

## GitHub Pages
1. Đẩy `index.html` lên một repository / Push `index.html` to a repository.
2. **Settings → Pages → Deploy from a branch → main / (root)**.
3. Mở link `https://<username>.github.io/<repo>/`.

Kỷ lục lưu trong `localStorage` của trình duyệt / High scores are stored in the browser's `localStorage`.
