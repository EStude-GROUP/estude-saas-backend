ALTER TABLE online_sessions
 ADD COLUMN meeting_passcode text NOT NULL DEFAULT '' CHECK(length(meeting_passcode)<=128),
 ADD CHECK(platform='ZOOM' OR meeting_passcode='');
