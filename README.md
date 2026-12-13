# rgw-benchmark (rgwbench)

Công cụ benchmark S3 cho Ceph RGW và mọi gateway S3 khác (ví dụ packgw), chạy theo kịch bản YAML.
Một binary Go tĩnh, không cần librados.

- Tải trộn PUT/GET/HEAD/DELETE theo tỉ lệ (ví dụ 90% ghi, 10% đọc), vòng kín theo số luồng hoặc giới hạn op/s.
- Phase đọc nguội: mỗi object preload được đọc đúng một lần, không trúng cache.
- Kiểm nội dung: nội dung object suy ra từ key (ChaCha8, hạt giống sha256(key)), GET so từng byte mà không cần lưu dữ liệu đã ghi.
- Độ trễ đo bằng histogram log-tuyến tính (sai số ~1%): mean, p50, p90, p99, p99.9, max cho từng loại op.
- Chạy lần lượt từng target với cùng kịch bản, in bảng so sánh với target đầu tiên, ghi kết quả JSON.
- Chốt an toàn: dừng phase khi tỉ lệ lỗi vượt ngưỡng, giới hạn concurrency và thời gian mỗi phase.

## Cài đặt và chạy

Docker (amd64 và arm64):

    docker run --rm benakaben24/rgw-benchmark example > scenario.yaml
    # sửa scenario.yaml, rồi:
    docker run --rm --network host -e RGW_ACCESS_KEY -e RGW_SECRET_KEY \
      -v "$PWD:/work" benakaben24/rgw-benchmark run -f scenario.yaml -out results

Từ mã nguồn (Go 1.27):

    CGO_ENABLED=0 go build -o bin/rgwbench ./cmd/rgwbench
    ./bin/rgwbench example > scenario.yaml
    export RGW_ACCESS_KEY=... RGW_SECRET_KEY=...
    ./bin/rgwbench run -f scenario.yaml                 # mọi target
    ./bin/rgwbench run -f scenario.yaml -targets rgw    # chỉ một số target
    ./bin/rgwbench report results/<file>.json           # in lại bảng từ file kết quả

Mã thoát: 0 khi ổn, 3 khi có phase bị dừng hoặc có object đọc về sai nội dung.

## Kịch bản YAML

Xem đầy đủ bằng `rgwbench example`. Các phần:

| Phần | Nội dung |
|---|---|
| `targets` | `name`, `endpoint`, `bucket`, `region` (mặc định `default`), `access_key_env` / `secret_key_env` (tên biến môi trường chứa key), `path_style` (mặc định true), `insecure_tls`, `checksum` (`when_required` mặc định; `when_supported` để SDK gửi aws-chunked kèm CRC, cần HTTPS), `create_bucket`, `cleanup` (xoá object đã ghi khi xong) |
| `workload` | `key_pattern` với `{camera}`, `{ts}` (yyyymmddhhmmss UTC), `{rand}`, `{seq}`; `cameras`; `size` là `fixed`, hoặc `min`/`max`, hoặc `dist: [{size, weight}]`; `verify` |
| `preload` | `objects`, `concurrency`, `rate`: ghi sẵn object cho GET và phase `cold` |
| `phases` | `name`, `mode` (`mix` mặc định hoặc `cold`), `duration`, `warmup` (không tính vào kết quả), `concurrency`, `rate` (op/s tối đa, 0 = không giới hạn), `mix: {put: 90, get: 10}`, `max_ops` |
| `safety` | `max_error_rate` (mặc định 5%), `min_ops`, `max_concurrency` (mặc định 256), `max_phase_seconds` (mặc định 1800), `report_interval`, `request_timeout` |

GET và HEAD chọn ngẫu nhiên trong các object đã ghi trong lần chạy (preload và PUT). Phase `cold` dùng các object preload chưa đọc.

## Kết quả

Mỗi lần chạy ghi một file `results/<tên-kịch-bản>-<thời-điểm>.json`: theo target và phase, mỗi loại op có
`ok`, `errors`, `ops_per_s`, `mb_per_s`, `mean_ms`, `p50_ms`, `p90_ms`, `p99_ms`, `p999_ms`, `max_ms`,
kèm `error_codes`, `first_error`, `verify_failures`, `aborted`. Ví dụ: `examples/result-dev-90-10.json`.

## Lưu ý

- **Credential chỉ qua biến môi trường.** Kịch bản chỉ ghi tên biến, không bao giờ chứa key.
- **Dùng bucket riêng cho benchmark**, không chạy vào bucket đang phục vụ thật. Bắt đầu với tải thấp và theo dõi `ceph -s`:
  cụm HDD dễ quá tải khi tăng concurrency.
- **Target packgw:** bucket phải được tạo trước trên RGW (bằng S3 trực tiếp vào RGW hoặc `radosgw-admin`), khai báo trong cấu hình packgw
  và trong `buckets.map` của HAProxy. Gọi `CreateBucket` qua HAProxy cho bucket đã nằm trong map sẽ vào packgw và bị trả 501,
  nên để `create_bucket: false`. packgw không cho DELETE từng object (dữ liệu chỉ xoá khi hết hạn), nên để `cleanup: false`.
- Phase `mix` có DELETE sẽ lỗi trên packgw vì lý do trên.
- Độ trễ đo theo vòng kín (worker đợi phản hồi rồi mới gửi tiếp). Khi đặt `rate`, request bị trễ vì cụm chậm không được tính bù.

## Kết quả mẫu trên cụm thử

Cụm thử Ceph 19.2.7 một máy: 6 OSD **HDD giả lập** (dm-delay, khoảng 150 IOPS mỗi đĩa), DB/WAL và index trên NVMe riêng.
Tải nhẹ: object 100 KB, 16 luồng, preload 2.000 object. RGW ghi vào pool EC 4+2; packgw vào pool EC 4+2 stripe_unit 64 KiB.
Không đại diện cho cụm thật.

| Phase | Op | RGW op/s | RGW p99 ms | packgw op/s | packgw p99 ms |
|---|---|---|---|---|---|
| put-only (30 s) | PUT | 106,8 | 304,7 | 105,5 | 244,8 |
| mixed-90-10 (60 s) | PUT | 99,6 | 333,2 | 104,6 | 242,3 |
| mixed-90-10 (60 s) | GET | 12,1 | 81,9 | 11,7 | 87,8 |
| cold-get (2.000 object) | GET | 317,9 | 249,7 | 230,6 | 259,8 |

0 lỗi, 0 object sai nội dung trên cả hai target. Ở 16 luồng, thông lượng PUT gần như bằng nhau (giới hạn bởi số luồng),
packgw có p99 PUT thấp hơn khoảng 20–27%; GET nguội packgw chậm hơn khoảng 27%.

## Docker Hub

Workflow `.github/workflows/docker.yml`:
- Chạy `go vet` và `go test`, rồi build mỗi kiến trúc trên runner cùng kiến trúc (`ubuntu-24.04` cho amd64,
  `ubuntu-24.04-arm` cho arm64) và đẩy tag có tiền tố `amd64-` / `arm64-`.
- Job cuối gộp hai tag thành manifest list cho các tag không tiền tố (`latest`, `main`, `sha-…`, phiên bản `v*`) và chạy thử image amd64.
- Pull request chỉ build, không đẩy.
- Cần environment `prod` trong repo với secret `DOCKER_HUB_USERNAME` và `DOCKER_HUB_PAT`.
- Runner `ubuntu-24.04-arm` chỉ miễn phí cho repo public. Repo private cần runner trả phí hoặc build arm64 qua QEMU.

## Phát triển

    go vet ./... && go test ./...
