INSERT INTO roles (id, role_name, description) VALUES
('r0000001-0000-0000-0000-000000000001', 'SUPER_ADMIN', 'Akses penuh ke seluruh sistem operasional'),
('r0000001-0000-0000-0000-000000000002', 'WAREHOUSE_STAFF', 'Operator stok dan pemrosesan barang di gudang'),
('r0000001-0000-0000-0000-000000000003', 'CUSTOMER', 'Pelanggan retail umum');

INSERT INTO users (id, email, password_hash, full_name, phone_number, is_active) VALUES
('u0000001-0000-0000-0000-000000000001', 'admin@nusantara.co.id', '$2a$10$UwQm.bwc/69L3mHOIx89VOgaeQhi9cJQvtTm.Y5/AbW2P7NRqgfBC', 'Budi Hartono (Admin)', '081122334455', TRUE),
('u0000001-0000-0000-0000-000000000003', 'wayan.putra@gmail.com', '$2a$10$UwQm.bwc/69L3mHOIx89VOgaeQhi9cJQvtTm.Y5/AbW2P7NRqgfBC', 'I Wayan Putra Adnyana', '081338001122', TRUE);